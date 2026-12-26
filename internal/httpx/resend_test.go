package httpx

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A server that moved answers 301. net/http follows it with a GET and no body,
// the new address answers 200 to that, and the alert was recorded as delivered
// although nobody ever received it.
func TestNotifierClientResendsThePostOnAMovedEndpoint(t *testing.T) {
	for _, code := range []int{http.StatusMovedPermanently, http.StatusFound} {
		var method, body, contentType string
		mux := http.NewServeMux()
		mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/b", code) })
		mux.HandleFunc("/b", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/c", code) })
		mux.HandleFunc("/c", func(_ http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			method, body, contentType = r.Method, string(raw), r.Header.Get("Content-Type")
		})
		srv := httptest.NewServer(mux)
		resp, err := NotifierClient(5*time.Second).Post(srv.URL+"/a", "application/json", strings.NewReader(`{"a":1}`))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		srv.Close()
		if method != http.MethodPost || body != `{"a":1}` || contentType != "application/json" {
			t.Errorf("%d: the new address got %s %q (%s), want the original POST", code, method, body, contentType)
		}
	}
}

// Another origin must not be handed the body, which may hold a credential, and
// 303 asks for a GET.
func TestThePostIsNotResentElsewhere(t *testing.T) {
	var method, body string
	record := func(_ http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		method, body = r.Method, string(raw)
	}
	other := httptest.NewServer(http.HandlerFunc(record))
	defer other.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("/other", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, http.StatusFound) })
	mux.HandleFunc("/see", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/end", http.StatusSeeOther) })
	mux.HandleFunc("/end", record)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	for _, path := range []string{"/other", "/see"} {
		resp, err := NotifierClient(5*time.Second).Post(srv.URL+path, "text/plain", strings.NewReader("secret"))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if method != http.MethodGet || body != "" {
			t.Errorf("%s: target got %s %q, want a bare GET", path, method, body)
		}
	}
}
