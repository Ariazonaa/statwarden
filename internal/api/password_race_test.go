package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/Ariazonaa/statwarden/internal/auth"
)

// racingStore runs a hook once, right after an account's credentials were read.
// That is the window every password check has: the hash is in hand and argon2 is
// still running, tens of milliseconds in which a recovery can complete.
type racingStore struct {
	*MemStore
	afterRead func()
	// staleUser, when set, is what GetUserByID answers for that account: a read
	// that a concurrent admin edit has just overtaken.
	staleUser *User
}

func (s *racingStore) fire() {
	if f := s.afterRead; f != nil {
		s.afterRead = nil
		f()
	}
}

func (s *racingStore) GetCredentialsByLogin(ctx context.Context, login string) (Credentials, error) {
	c, err := s.MemStore.GetCredentialsByLogin(ctx, login)
	s.fire()
	return c, err
}

func (s *racingStore) GetCredentialsByID(ctx context.Context, id int64) (Credentials, error) {
	c, err := s.MemStore.GetCredentialsByID(ctx, id)
	s.fire()
	return c, err
}

func (s *racingStore) GetUserByID(ctx context.Context, id int64) (User, error) {
	if s.staleUser != nil && s.staleUser.ID == id {
		return *s.staleUser, nil
	}
	return s.MemStore.GetUserByID(ctx, id)
}

// newRacingHarness returns a harness with an admin, that admin's session, and a
// function which arms the store so the owner's recovery to newPassword lands
// inside the next credential check.
func newRacingHarness(t *testing.T) (h *harness, store *racingStore, admin *session, arm func()) {
	t.Helper()
	store = &racingStore{MemStore: NewMemStore()}
	h = newHarnessTweaked(t, func(o *Options) { o.Store = store })
	h.store = store.MemStore
	admin = h.setupAdmin()
	arm = func() {
		token, err := auth.NewToken()
		if err != nil {
			t.Fatalf("NewToken: %v", err)
		}
		now := time.Now()
		if _, err := store.CreatePasswordReset(t.Context(), PasswordReset{
			UserID: admin.userID, TokenHash: auth.HashToken(token),
			ExpiresAt: now.Add(time.Hour), CreatedAt: now,
		}); err != nil {
			t.Fatalf("CreatePasswordReset: %v", err)
		}
		store.afterRead = func() {
			rec := h.request(http.MethodPost, "/api/v1/auth/password-reset/confirm",
				passwordResetConfirmRequest{Token: token, NewPassword: recoveredPassword})
			if rec.Code != http.StatusNoContent {
				t.Fatalf("confirm reset = %d, body %s", rec.Code, rec.Body.String())
			}
		}
	}
	return h, store, admin, arm
}

const recoveredPassword = "chosen-by-the-owner"

// A recovery ends every session of the account. A login that had verified the
// old password just before it, and inserts its session just after, used to
// come out of that with a session the recovery never saw.
func TestALoginOvertakenByAPasswordResetGetsNoSession(t *testing.T) {
	h, store, admin, arm := newRacingHarness(t)
	arm()

	if _, code := h.login("admin@example.com", "supersecret", ""); code != http.StatusUnauthorized {
		t.Errorf("login with the replaced password = %d, want 401", code)
	}
	sessions, err := store.ListSessionsByUser(t.Context(), admin.userID)
	if err != nil {
		t.Fatalf("ListSessionsByUser: %v", err)
	}
	if len(sessions) != 0 {
		t.Fatalf("%d sessions survive the reset, want none", len(sessions))
	}
}

// The same window in the password change overwrote the password the owner had
// just set, which handed the account straight back.
func TestAPasswordChangeCannotOverwriteAnOvertakingReset(t *testing.T) {
	h, _, admin, arm := newRacingHarness(t)
	arm()

	rec := h.requestWith(http.MethodPut, "/api/v1/me/password",
		changePasswordRequest{CurrentPassword: "supersecret", NewPassword: "chosen-by-the-thief"}, admin)
	if rec.Code != http.StatusForbidden {
		t.Errorf("change checked against the replaced password = %d, want 403; body %s", rec.Code, rec.Body.String())
	}
	if _, code := h.login("admin@example.com", recoveredPassword, ""); code != http.StatusOK {
		t.Fatalf("owner's login after the recovery = %d, want 200", code)
	}
}

// An API key inserted after the recovery revoked the keys outlives it.
func TestAnAPIKeyCannotBeMintedPastAPasswordReset(t *testing.T) {
	h, store, admin, arm := newRacingHarness(t)
	arm()

	rec := h.requestWith(http.MethodPost, "/api/v1/me/api-keys", createAPIKeyRequest{
		Name: "late", Scopes: []string{ScopeRead}, stepUp: stepUp{Password: "supersecret"},
	}, admin)
	if rec.Code != http.StatusForbidden {
		t.Errorf("key minted with the replaced password = %d, want 403; body %s", rec.Code, rec.Body.String())
	}
	keys, err := store.ListAPIKeys(t.Context(), admin.userID)
	if err != nil {
		t.Fatalf("ListAPIKeys: %v", err)
	}
	if len(keys) != 0 {
		t.Fatalf("%d API keys survive the reset, want none", len(keys))
	}
}

// The address is where the next reset link goes, so moving it past a recovery
// undoes the recovery.
func TestAnAddressChangeCannotLandPastAPasswordReset(t *testing.T) {
	h, store, admin, arm := newRacingHarness(t)
	arm()

	rec := h.requestWith(http.MethodPut, "/api/v1/me/email",
		changeEmailRequest{CurrentPassword: "supersecret", Email: "thief@example.net"}, admin)
	if rec.Code != http.StatusForbidden {
		t.Errorf("address change with the replaced password = %d, want 403; body %s", rec.Code, rec.Body.String())
	}
	u, err := store.GetUserByID(t.Context(), admin.userID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if u.Email != "admin@example.com" {
		t.Fatalf("address = %q, want it unchanged", u.Email)
	}
}

// Changing one's own address writes the address and nothing else. It used to
// write back the role and the active flag it had read a moment earlier, so an
// admin's demotion or deactivation landing in between was silently undone.
func TestAnAddressChangeDoesNotUndoADemotion(t *testing.T) {
	h, store, admin, _ := newRacingHarness(t)
	second := h.createUser(admin, "second@example.com", "admin")
	before, err := store.GetUserByID(t.Context(), second.userID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if _, err := store.UpdateUserGuarded(t.Context(), second.userID, before.Email, before.Username,
		"Renamed", "viewer", false); err != nil {
		t.Fatalf("demote: %v", err)
	}
	store.staleUser = &before

	rec := h.requestWith(http.MethodPut, "/api/v1/me/email",
		changeEmailRequest{CurrentPassword: "supersecret", Email: "moved@example.com"}, second)
	if rec.Code != http.StatusOK {
		t.Fatalf("address change = %d, body %s", rec.Code, rec.Body.String())
	}
	after, err := store.MemStore.GetUserByID(t.Context(), second.userID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if after.Email != "moved@example.com" {
		t.Errorf("address = %q, want the new one", after.Email)
	}
	if string(after.Role) != "viewer" || after.IsActive || after.DisplayName != "Renamed" {
		t.Fatalf("role %s, active %v, name %q: the address change wrote back what it had read",
			after.Role, after.IsActive, after.DisplayName)
	}
}
