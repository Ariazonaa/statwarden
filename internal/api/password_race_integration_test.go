//go:build integration

package api

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestPasswordWritesWaitForAConcurrentReset covers what MemStore's mutex cannot
// show: a write that rests on a password check meets a password change which is
// still uncommitted. It has to wait for that change and then be refused.
// Reading the old hash past it would insert a session, or a key, that the
// revocation never sees.
func TestPasswordWritesWaitForAConcurrentReset(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	for name, write := range map[string]func(s *PgStore, userID int64) error{
		"session": func(s *PgStore, userID int64) error {
			return s.CreateVerifiedSession(ctx, Session{
				ID: "late", UserID: userID, CreatedAt: now, ExpiresAt: now.Add(time.Hour), LastSeenAt: now,
			}, "old-hash")
		},
		"api key": func(s *PgStore, userID int64) error {
			_, err := s.CreateVerifiedAPIKey(ctx, APIKey{
				UserID: userID, Name: "k", Prefix: "p", KeyHash: "late", Scopes: []string{ScopeRead},
			}, "old-hash")
			return err
		},
		"password": func(s *PgStore, userID int64) error {
			return s.ChangeVerifiedPassword(ctx, userID, "old-hash", "thief-hash", "")
		},
		"address": func(s *PgStore, userID int64) error {
			_, err := s.ChangeVerifiedEmail(ctx, userID, "old-hash", "thief@example.com")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			store := newPgStore(t)
			u, err := store.CreateUser(ctx, "owner@example.com", "owner", "old-hash", "Owner", "admin")
			if err != nil {
				t.Fatalf("CreateUser: %v", err)
			}
			tx, err := testPool.Begin(ctx)
			if err != nil {
				t.Fatalf("begin: %v", err)
			}
			defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
			if _, err := tx.Exec(ctx,
				`UPDATE users SET password_hash = 'new-hash' WHERE id = $1`, u.ID); err != nil {
				t.Fatalf("change the password: %v", err)
			}

			done := make(chan error, 1)
			go func() { done <- write(store, u.ID) }()
			select {
			case err := <-done:
				t.Fatalf("the write did not wait for the open password change: %v", err)
			case <-time.After(300 * time.Millisecond):
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatalf("commit: %v", err)
			}
			if err := <-done; !errors.Is(err, ErrPasswordChanged) {
				t.Fatalf("write after the password change = %v, want ErrPasswordChanged", err)
			}
		})
	}
}
