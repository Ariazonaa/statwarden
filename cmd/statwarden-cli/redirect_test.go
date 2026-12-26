package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// net/http turns a DELETE or POST into a GET when it follows a 301. The GET
// answered 200, and the CLI reported a delete that never happened.
func TestClientRefusesARedirectThatChangesTheMethod(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/old/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/new"+r.URL.Path[len("/old"):], http.StatusMovedPermanently)
	})
	mux.HandleFunc("/new/", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"id":5}`)) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := newClient(clientOptions{BaseURL: srv.URL + "/old", APIKey: "test-secret"})
	if err := c.DeleteMonitor(t.Context(), 5); err == nil {
		t.Error("the delete was reported as done although only a GET was sent")
	}
	if m, err := c.GetMonitor(t.Context(), 5); err != nil || m.ID != 5 {
		t.Errorf("a read must still follow the redirect: %+v, %v", m, err)
	}
}
