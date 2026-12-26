package webpush

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/Ariazonaa/statwarden/internal/domain"
)

// pushTarget starts a push service and returns a complete config for it, plus
// the Authorization header of the last request it accepted.
func pushTarget(t *testing.T, subject string) (cfg json.RawMessage, auth *string) {
	t.Helper()
	auth = new(string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*auth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(srv.Close)
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	client, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	b64 := base64.RawURLEncoding.EncodeToString
	cfg, err = json.Marshal(map[string]any{
		"vapid_public_key": pub, "vapid_private_key": priv, "subject": subject,
		"subscription": map[string]any{"endpoint": srv.URL, "keys": map[string]string{
			"p256dh": b64(client.PublicKey().Bytes()), "auth": b64(make([]byte, 16)),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return cfg, auth
}

// webpush-go puts "mailto:" in front of every subject that is not https, so the
// form Validate asks for was signed as "mailto:mailto:…".
func TestVAPIDSubjectIsNotPrefixedTwice(t *testing.T) {
	for _, subject := range []string{"mailto:ops@example.com", "https://status.example.com"} {
		cfg, auth := pushTarget(t, subject)
		if err := New().Send(t.Context(), cfg, domain.NotificationEvent{Kind: domain.EventKindTest, Title: "t"}); err != nil {
			t.Fatal(err)
		}
		parts := strings.Split(strings.TrimPrefix(*auth, "vapid t="), ".")
		if len(parts) != 3 {
			t.Fatalf("Authorization = %q", *auth)
		}
		raw, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil {
			t.Fatal(err)
		}
		var claims struct {
			Sub string `json:"sub"`
		}
		if err := json.Unmarshal(raw, &claims); err != nil {
			t.Fatal(err)
		}
		if claims.Sub != subject {
			t.Errorf("sub = %q, want %q", claims.Sub, subject)
		}
	}
}

// A push message holds just under 4 KiB; a longer one fails before it is sent.
func TestALongMessageIsShortenedToFit(t *testing.T) {
	cfg, auth := pushTarget(t, "mailto:ops@example.com")
	if err := New().Send(t.Context(), cfg, domain.NotificationEvent{
		Kind: domain.EventKindDown, Title: "API is DOWN", Body: strings.Repeat("ü<", 3000),
		MonitorURL: "https://api.example.com/?q=" + strings.Repeat("x", 5000),
	}); err != nil {
		t.Fatalf("Send error = %v", err)
	}
	if *auth == "" {
		t.Fatal("nothing reached the push service")
	}
}
