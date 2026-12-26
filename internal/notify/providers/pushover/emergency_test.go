package pushover

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ariazonaa/statwarden/internal/domain"
)

// Pushover refuses an emergency message without retry and expire, so a channel
// set to priority 2 passed Validate and then failed every single delivery.
func TestEmergencyPriorityCarriesRetryAndExpire(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("priority") == "2" && (r.FormValue("retry") == "" || r.FormValue("expire") == "") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"status":0,"errors":["retry and expire are required"]}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":1}`))
	}))
	defer srv.Close()
	n := New()
	n.baseURL = srv.URL
	cfg := json.RawMessage(`{"token":"t","user":"u","priority":2}`)
	if err := n.Send(t.Context(), cfg, domain.NotificationEvent{Kind: domain.EventKindDown, Title: "t", Body: "b"}); err != nil {
		t.Fatalf("Send error = %v", err)
	}
}

func TestFieldsStayWithinTheAPILimits(t *testing.T) {
	form := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		for _, k := range []string{"message", "title", "url", "url_title"} {
			form[k] = r.FormValue(k)
		}
	}))
	defer srv.Close()
	n := New()
	n.baseURL = srv.URL
	name := strings.Repeat("n", 200)
	link := "https://api.example.com/?q=" + strings.Repeat("x", 600)
	if err := n.Send(t.Context(), json.RawMessage(`{"token":"t","user":"u"}`), domain.NotificationEvent{
		Kind: domain.EventKindDown, MonitorName: name, MonitorURL: "https://api.example.com",
		Title: strings.Repeat("t", 300), Body: strings.Repeat("b", 2000),
	}); err != nil {
		t.Fatal(err)
	}
	for k, limit := range map[string]int{"message": 1024, "title": 250, "url_title": 100} {
		if got := len([]rune(form[k])); got == 0 || got > limit {
			t.Errorf("%s has %d characters, limit %d", k, got, limit)
		}
	}
	if err := n.Send(t.Context(), json.RawMessage(`{"token":"t","user":"u"}`), domain.NotificationEvent{
		Kind: domain.EventKindDown, MonitorName: "API", MonitorURL: link, Title: "t", Body: "b",
	}); err != nil {
		t.Fatal(err)
	}
	if form["url"] != "" {
		t.Errorf("a %d-character url was sent, limit 512", len(form["url"]))
	}
}
