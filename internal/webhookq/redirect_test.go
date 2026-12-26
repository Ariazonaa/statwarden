package webhookq

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A collector behind an http→https or trailing-slash redirect got a GET without
// a body and answered 200, and the event counted as delivered.
func TestDeliverResendsThePayloadOnAMovedEndpoint(t *testing.T) {
	var method, body string
	mux := http.NewServeMux()
	mux.HandleFunc("/hook", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/hook/", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/hook/", func(_ http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		method, body = r.Method, string(raw)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if err := New[string](Options{}).Deliver(context.Background(), srv.URL+"/hook", "", "event"); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || body != `"event"` {
		t.Fatalf("the collector got %s %q, want the POST with its payload", method, body)
	}
}
