package service

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/SideCloudGroup/NLang/internal/database"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPostgresAuth(t *testing.T) {
	dsn := os.Getenv("NLANG_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set NLANG_TEST_POSTGRES_DSN to test against PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx := t.Context()
	err = db.WithContext(ctx).Connection(func(conn *gorm.DB) error {
		// A pinned connection and its private search path isolate both the
		// migration history and admin sessions from other tests and databases.
		if err := conn.Exec("CREATE TEMP TABLE fixture_bootstrap (id integer)").Error; err != nil {
			return err
		}
		if err := conn.Exec("SET search_path TO pg_temp").Error; err != nil {
			return err
		}
		if err := database.Migrate(ctx, conn); err != nil {
			return err
		}
		const first = "first-test-password"
		const next = "changed-test-password"
		auth := NewAuthService(conn)
		if err := auth.Bootstrap(ctx, ""); !errors.Is(err, ErrPassword) {
			t.Fatalf("bootstrap without initial password: %v", err)
		}
		if err := auth.Bootstrap(ctx, first); err != nil {
			return err
		}
		if err := auth.Bootstrap(ctx, "another-test-password"); err != nil {
			return err
		}
		if err := auth.Bootstrap(ctx, ""); err != nil {
			return err
		}
		rejectLogin := func(name, password string) {
			t.Helper()
			if _, err := auth.Login(ctx, name, password); !errors.Is(err, ErrCredentials) {
				t.Fatalf("expected rejected login for %q, got %v", name, err)
			}
		}
		rejectLogin("admin", "another-test-password")
		rejectLogin("unknown", first)
		login := func(password string) Session {
			t.Helper()
			s, err := auth.Login(ctx, "admin", password)
			if err != nil {
				t.Fatal(err)
			}
			if s.Username != "admin" || s.Token == "" || !s.ExpiresAt.After(time.Now()) {
				t.Fatal("login did not return an active admin session")
			}
			user, err := auth.User(ctx, s.Token)
			if err != nil || user != "admin" {
				t.Fatalf("active session user = %q, %v", user, err)
			}
			return s
		}
		rejectSession := func(token string) {
			t.Helper()
			if _, err := auth.User(ctx, token); !errors.Is(err, ErrSession) {
				t.Fatalf("expected rejected session, got %v", err)
			}
		}
		expired := login(first)
		result := conn.Exec("UPDATE admin_sessions SET expires_at = now() - interval '1 second' WHERE token_hash = ?", digest(expired.Token))
		if result.Error != nil || result.RowsAffected != 1 {
			t.Fatalf("expire session: affected=%d, error=%v", result.RowsAffected, result.Error)
		}
		rejectSession(expired.Token)
		loggedOut := login(first)
		web, mcp := login(first), login(first)
		if web.Token == mcp.Token {
			t.Fatal("separate logins returned the same token")
		}
		if err := auth.Logout(ctx, loggedOut.Token); err != nil {
			return err
		}
		rejectSession(loggedOut.Token)

		if err := auth.ChangePassword(ctx, "admin", "incorrect", next); !errors.Is(err, ErrCredentials) {
			t.Fatalf("change with incorrect current password: %v", err)
		}
		if err := auth.ChangePassword(ctx, "admin", first, "too short"); !errors.Is(err, ErrPassword) {
			t.Fatalf("change to invalid password: %v", err)
		}
		for _, s := range []Session{web, mcp} {
			if _, err := auth.User(ctx, s.Token); err != nil {
				t.Fatalf("an unrelated logout or failed change revoked an active session: %v", err)
			}
		}
		if err := auth.ChangePassword(ctx, "admin", first, next); err != nil {
			return err
		}
		rejectSession(web.Token)
		rejectSession(mcp.Token)
		if err := auth.Bootstrap(ctx, first); err != nil {
			return err
		}
		rejectLogin("admin", first)
		login(next)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
