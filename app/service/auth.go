package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var (
	ErrCredentials = errors.New("用户名或密码错误")
	ErrSession     = errors.New("请重新登录")
	ErrPassword    = errors.New("密码长度应为 12 至 72 字节")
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
	db := s.db.WithContext(ctx)
	var exists bool
	if err := db.Raw("SELECT EXISTS (SELECT 1 FROM admins WHERE username = 'admin')").Scan(&exists).Error; err != nil {
		return err
	}
	if exists {
		return nil
	}
	hash, err := passwordHash(password)
	if err != nil {
		return fmt.Errorf("首次启动请设置 NLANG_ADMIN_PASSWORD: %w", err)
	}
	return db.Exec("INSERT INTO admins (username,password_hash) VALUES ('admin',?) ON CONFLICT (username) DO NOTHING", string(hash)).Error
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
	if username != "admin" || password == "" || len(password) > 72 {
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
	if len(token) != base64.RawURLEncoding.EncodedLen(32) {
		return "", ErrSession
	}
	var username string
	result := s.db.WithContext(ctx).Raw(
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
		if err := tx.Exec("UPDATE admins SET password_hash = ? WHERE id = ?", string(hash), admin.ID).Error; err != nil {
			return err
		}
		return tx.Exec("DELETE FROM admin_sessions WHERE admin_id = ?", admin.ID).Error
	})
}
