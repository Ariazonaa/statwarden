package api

import (
	"net/http"
	"testing"

	"github.com/Ariazonaa/statwarden/internal/auth"
	"github.com/Ariazonaa/statwarden/internal/notify/secrets"
)

// TestThePasswordAloneDoesNotRefillTheSecondFactorBudget pins that a check
// which proves only the password leaves the failure count of a 2FA account
// alone.
//
// The password and address changes ask for the password and nothing else, but
// cleared the budget the authenticator codes draw on too. Someone holding a
// session and the password, and lacking only the second factor, could guess
// four codes, clear the count with a password change that fails validation, and
// go on guessing until 2FA was off.
func TestThePasswordAloneDoesNotRefillTheSecondFactorBudget(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		body       any
	}{
		{"password change", "/api/v1/me/password",
			changePasswordRequest{CurrentPassword: "supersecret", NewPassword: "x"}},
		{"address change", "/api/v1/me/email",
			changeEmailRequest{CurrentPassword: "supersecret", Email: "not-an-address"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			box, err := secrets.New("test-key-for-reauth-budget")
			if err != nil {
				t.Fatalf("new box: %v", err)
			}
			h := newHarnessWithBox(t, box)
			admin := h.setupAdmin()
			secret, err := auth.NewTOTPSecret()
			if err != nil {
				t.Fatalf("NewTOTPSecret: %v", err)
			}
			if err := h.store.SetUserTOTP(t.Context(), admin.userID, secret, true, nil); err != nil {
				t.Fatalf("enable 2FA: %v", err)
			}
			guess := func() int {
				return h.requestWith(http.MethodPost, "/api/v1/me/totp/disable",
					stepUp{Password: "supersecret", TOTPCode: "not-a-code"}, admin).Code
			}

			for i := range lockoutThreshold - 1 {
				if code := guess(); code != http.StatusForbidden {
					t.Fatalf("wrong code %d = %d, want 403", i+1, code)
				}
			}
			rec := h.requestWith(http.MethodPut, tc.path, tc.body, admin)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s with the right password = %d, want 400; body %s", tc.name, rec.Code, rec.Body.String())
			}
			if code := guess(); code != http.StatusForbidden {
				t.Fatalf("last wrong code of the budget = %d, want 403", code)
			}
			if code := guess(); code != http.StatusTooManyRequests {
				t.Fatalf("wrong code past the budget = %d, want 429: the password alone refilled it", code)
			}
		})
	}
}
