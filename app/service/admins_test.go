package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPostgresMultiAdmin(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	db := isolatedSchemaDB(t, ctx)
	auth := NewAuthService(db)
	const original = "initial-test-password"
	const staff = "staff-test-password"
	const updated = "updated-test-password"
	const recovery = "recovery-test-password"
	check := func(got, want error) {
		t.Helper()
		if !errors.Is(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	login := func(name, pwd string) Session {
		t.Helper()
		s, err := auth.Login(ctx, name, pwd)
		check(err, nil)
		if s.Username != name {
			t.Fatalf("login returned user %q", s.Username)
		}
		return s
	}
	checkSession := func(s Session, want string) {
		t.Helper()
		name, err := auth.User(ctx, s.Token)
		if want == "" {
			check(err, ErrSession)
		} else {
			check(err, nil)
		}
		if name != want {
			t.Fatalf("session username %q, want %q", name, want)
		}
	}
	check(auth.Bootstrap(ctx, original), nil)
	admin := login("admin", original)
	check(auth.DeleteAdmin(ctx, admin.Token, "admin"), ErrLastAdmin)
	check(auth.CreateAdmin(ctx, "revoked", "person", staff), ErrSession)
	check(auth.CreateAdmin(ctx, admin.Token, " invalid ", staff), ErrUsername)
	check(auth.CreateAdmin(ctx, admin.Token, "staff", staff), nil)
	check(auth.CreateAdmin(ctx, admin.Token, "staff", original), ErrAdminExists)
	users, err := auth.ListAdmins(ctx)
	check(err, nil)
	if len(users) != 2 || users[0].Username != "admin" || users[1].Username != "staff" {
		t.Fatal("unexpected admin list")
	}
	first := login("staff", staff)
	second := login("staff", staff)
	check(auth.ChangePassword(ctx, "staff", staff, updated), nil)
	checkSession(first, "")
	checkSession(second, "")
	checkSession(admin, "admin")
	second = login("staff", updated)
	check(auth.ResetPassword(ctx, "missing", recovery), ErrAdminNotFound)
	check(auth.ResetPassword(ctx, "staff", "short"), ErrPassword)
	checkSession(second, "staff")
	check(auth.ResetPassword(ctx, "staff", recovery), nil)
	checkSession(second, "")
	checkSession(admin, "admin")
	_, err = auth.Login(ctx, "staff", updated)
	check(err, ErrCredentials)
	second = login("staff", recovery)
	check(auth.DeleteAdmin(ctx, second.Token, "admin"), nil)
	checkSession(admin, "")
	check(auth.CreateAdmin(ctx, admin.Token, "stranger", staff), ErrSession)
	check(auth.Bootstrap(ctx, ""), nil)
	check(auth.Bootstrap(ctx, original), nil)
	_, err = auth.Login(ctx, "admin", original)
	check(err, ErrCredentials)
	check(auth.CreateAdmin(ctx, second.Token, "other", staff), nil)
	other := login("other", staff)
	// Two managers simultaneously deleting their own accounts must leave one
	// usable session and exactly one manager. Any deadlock fails this test.
	start := make(chan struct{})
	out := make(chan error, 2)
	for _, s := range []Session{second, other} {
		go func() { <-start; out <- auth.DeleteAdmin(ctx, s.Token, s.Username) }()
	}
	close(start)
	a, b := <-out, <-out
	if !(a == nil && errors.Is(b, ErrLastAdmin) || b == nil && errors.Is(a, ErrLastAdmin)) {
		t.Fatalf("concurrent deletes: %v, %v", a, b)
	}
	users, err = auth.ListAdmins(ctx)
	check(err, nil)
	if len(users) != 1 {
		t.Fatalf("remaining admins = %d", len(users))
	}
	for _, s := range []Session{second, other} {
		if s.Username == users[0].Username {
			checkSession(s, s.Username)
		} else {
			checkSession(s, "")
		}
	}
}
