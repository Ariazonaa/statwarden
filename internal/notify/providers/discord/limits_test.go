package discord

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ariazonaa/statwarden/internal/domain"
)

// Discord answers 400 to an embed with any field over its limit, so a monitor
// with a very long URL never alerted.
func TestEmbedStaysWithinTheAPILimits(t *testing.T) {
	var got payload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	link := "https://api.example.com/?q=" + strings.Repeat("x", 5000)
	if err := New().Send(t.Context(), json.RawMessage(`{"webhook_url":"`+srv.URL+`"}`), domain.NotificationEvent{
		Kind: domain.EventKindDown, MonitorName: "API", MonitorURL: link,
		Title: strings.Repeat("t", 300), Body: link,
	}); err != nil {
		t.Fatal(err)
	}
	em := got.Embeds[0]
	if n := len([]rune(em.Title)); n > 256 {
		t.Errorf("title has %d characters, limit 256", n)
	}
	if n := len([]rune(em.Description)); n > 4096 {
		t.Errorf("description has %d characters, limit 4096", n)
	}
	for _, f := range em.Fields {
		if n := len([]rune(f.Value)); n > 1024 {
			t.Errorf("field %s has %d characters, limit 1024", f.Name, n)
		}
	}
}
