package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var (
	ErrCredentials   = errors.New("用户名或密码错误")
	ErrSession       = errors.New("请重新登录")
	ErrPassword      = errors.New("密码长度应为 12 至 72 字节")
	ErrUsername      = errors.New("用户名应为 1 至 64 个可打印字符，首尾不能含空白")
	ErrAdminExists   = errors.New("管理员已存在")
	ErrAdminNotFound = errors.New("管理员不存在")
	ErrLastAdmin     = errors.New("至少需要保留一个管理员")
)

const SessionLifetime = 24 * time.Hour

type AuthService struct{ db *gorm.DB }

func NewAuthService(db *gorm.DB) *AuthService { return &AuthService{db: db} }

func passwordHash(password string) ([]byte, error) {
	if len(password) < 12 || len(password) > 72 {
		return nil, ErrPassword
	}
	return bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
}

func (s *AuthService) Bootstrap(ctx context.Context, password string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockAdmins(tx); err != nil {
			return err
		}
		var exists bool
		if err := tx.Raw("SELECT EXISTS (SELECT 1 FROM admins)").Scan(&exists).Error; err != nil {
			return err
		}
		if exists {
			return nil
		}
		hash, err := passwordHash(password)
		if err != nil {
			return fmt.Errorf("首次启动请设置 NLANG_ADMIN_PASSWORD: %w", err)
		}
		return tx.Exec("INSERT INTO admins (username,password_hash) VALUES ('admin',?)", string(hash)).Error
	})
}

// Membership changes acquire this lock before inspecting an account or session.
// EXCLUSIVE also serializes them with the row locks used for login and password changes.
func lockAdmins(tx *gorm.DB) error {
	return tx.Exec("LOCK TABLE admins IN EXCLUSIVE MODE").Error
}

type Admin struct {
	Username string `json:"username"`
}

func validUsername(name string) bool {
	return name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= 64 &&
		strings.TrimSpace(name) == name && strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func (s *AuthService) ListAdmins(ctx context.Context) ([]Admin, error) {
	admins := []Admin{}
	err := s.db.WithContext(ctx).Raw("SELECT username FROM admins ORDER BY username").Scan(&admins).Error
	return admins, err
}

// A session may have been revoked while this request waited on another change.
func (s *AuthService) editAdmins(ctx context.Context, token string, edit func(*gorm.DB) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockAdmins(tx); err != nil {
			return err
		}
		if _, err := sessionUser(tx, token); err != nil {
			return err
		}
		return edit(tx)
	})
}

func (s *AuthService) CreateAdmin(ctx context.Context, token, username, password string) error {
	if !validUsername(username) {
		return ErrUsername
	}
	hash, err := passwordHash(password)
	if err != nil {
		return err
	}
	return s.editAdmins(ctx, token, func(tx *gorm.DB) error {
		result := tx.Exec("INSERT INTO admins(username,password_hash) VALUES (?,?) ON CONFLICT (username) DO NOTHING", username, string(hash))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrAdminExists
		}
		return nil
	})
}

func (s *AuthService) DeleteAdmin(ctx context.Context, token, username string) error {
	if !validUsername(username) {
		return ErrUsername
	}
	return s.editAdmins(ctx, token, func(tx *gorm.DB) error {
		var count int64
		if err := tx.Raw("SELECT count(*) FROM admins").Scan(&count).Error; err != nil {
			return err
		}
		result := tx.Exec("DELETE FROM admins WHERE username = ?", username)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrAdminNotFound
		}
		// Returning an error rolls back the deletion and its session cascade.
		if count <= 1 {
			return ErrLastAdmin
		}
		return nil
	})
}

type Session struct {
	Username  string
	Token     string
	ExpiresAt time.Time
}

func digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *AuthService) Login(ctx context.Context, username, password string) (Session, error) {
	if !validUsername(username) || password == "" || len(password) > 72 {
		return Session{}, ErrCredentials
	}
	var session Session
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var admin struct {
			ID           int64
			PasswordHash string
		}
		// Password changes take the exclusive lock, including session revocation.
		result := tx.Raw("SELECT id, password_hash FROM admins WHERE username = ? FOR SHARE", username).Scan(&admin)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 || bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(password)) != nil {
			return ErrCredentials
		}
		secret := make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return err
		}
		session = Session{Username: username, Token: base64.RawURLEncoding.EncodeToString(secret), ExpiresAt: time.Now().UTC().Add(SessionLifetime)}
		if err := tx.Exec("DELETE FROM admin_sessions WHERE expires_at <= now()").Error; err != nil {
			return err
		}
		return tx.Exec("INSERT INTO admin_sessions(token_hash,admin_id,expires_at) VALUES (?,?,?)", digest(session.Token), admin.ID, session.ExpiresAt).Error
	})
	if err != nil {
		return Session{}, err
	}
	return session, nil
}

func (s *AuthService) User(ctx context.Context, token string) (string, error) {
	return sessionUser(s.db.WithContext(ctx), token)
}

func sessionUser(db *gorm.DB, token string) (string, error) {
	if len(token) != base64.RawURLEncoding.EncodedLen(32) {
		return "", ErrSession
	}
	var username string
	result := db.Raw(
		"SELECT a.username FROM admin_sessions s JOIN admins a ON s.admin_id = a.id WHERE token_hash = ? AND expires_at > now()", digest(token),
	).Scan(&username)
	if result.Error != nil {
		return "", result.Error
	}
	if result.RowsAffected == 0 {
		return "", ErrSession
	}
	return username, nil
}

func (s *AuthService) Logout(ctx context.Context, token string) error {
	return s.db.WithContext(ctx).Exec("DELETE FROM admin_sessions WHERE token_hash = ?", digest(token)).Error
}

func (s *AuthService) ChangePassword(ctx context.Context, username, current, next string) error {
	if len(current) > 72 {
		return ErrCredentials
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var admin struct {
			ID           int64
			PasswordHash string
		}
		result := tx.Raw("SELECT id, password_hash FROM admins WHERE username = ? FOR UPDATE", username).Scan(&admin)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 || bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(current)) != nil {
			return ErrCredentials
		}
		hash, err := passwordHash(next)
		if err != nil {
			return err
		}
		return setPassword(tx, admin.ID, hash)
	})
}

// ResetPassword changes an existing account through the local recovery command.
func (s *AuthService) ResetPassword(ctx context.Context, username, password string) error {
	if !validUsername(username) {
		return ErrUsername
	}
	hash, err := passwordHash(password)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var id int64
		result := tx.Raw("SELECT id FROM admins WHERE username = ? FOR UPDATE", username).Scan(&id)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrAdminNotFound
		}
		return setPassword(tx, id, hash)
	})
}

func setPassword(tx *gorm.DB, id int64, hash []byte) error {
	if err := tx.Exec("UPDATE admins SET password_hash = ? WHERE id = ?", string(hash), id).Error; err != nil {
		return err
	}
	return tx.Exec("DELETE FROM admin_sessions WHERE admin_id = ?", id).Error
}
