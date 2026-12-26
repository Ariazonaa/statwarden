package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The anonymous brakes besides the login one counted single IPv6 addresses, so
// a client walking its own /64 had a fresh budget on every request. See
// TestLoginBrakesTreatAnIPv6Slash64AsOneClient for the login side.

func TestPagePasswordLockoutCoversTheWholeSlash64(t *testing.T) {
	h := newHarness(t)
	admin := h.setupAdmin()
	pub := true
	h.createPage(admin, statusPageRequest{Slug: "vault", Title: "Vault", Published: &pub, Password: "hunter2"})

	for i := range lockoutThreshold {
		peer := fmt.Sprintf("[2001:db8:1:2::%x]:4000", i+1)
		if rec := h.pagePasswordReq(t.Context(), "vault", "wrong", peer); rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong attempt %d = %d, want 401", i+1, rec.Code)
		}
	}
	if rec := h.pagePasswordReq(t.Context(), "vault", "wrong", "[2001:db8:1:2::ffff]:4000"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("attempt from a fresh address of the same /64 = %d, want 429", rec.Code)
	}
	if rec := h.pagePasswordReq(t.Context(), "vault", "hunter2", "[2001:db8:1:3::1]:4000"); rec.Code != http.StatusOK {
		t.Fatalf("right password from a neighbouring /64 = %d, want 200", rec.Code)
	}
}

func TestPublicLimiterCountsTheWholeSlash64(t *testing.T) {
	h := newHarness(t)
	h.setupAdmin()
	for i := range publicRateLimit {
		peer := fmt.Sprintf("[2001:db8:1:2::%x]:4000", i+1)
		if rec := h.requestFrom(http.MethodGet, "/api/v1/public/status/none", nil, peer); rec.Code != http.StatusNotFound {
			t.Fatalf("request %d = %d, want 404", i+1, rec.Code)
		}
	}
	if rec := h.requestFrom(http.MethodGet, "/api/v1/public/status/none", nil, "[2001:db8:1:2::ffff]:4000"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("request past the budget from a fresh address of the same /64 = %d, want 429", rec.Code)
	}
	if rec := h.requestFrom(http.MethodGet, "/api/v1/public/status/none", nil, "[2001:db8:1:3::1]:4000"); rec.Code != http.StatusNotFound {
		t.Fatalf("request from a neighbouring /64 = %d, want 404", rec.Code)
	}
}

// The hub caps anonymous sockets per peer string, so the string has to name the
// client and not one of its addresses.
func TestWebSocketPeerIsTheSlash64(t *testing.T) {
	hub := &recordingWSHub{}
	h := newHarnessTweaked(t, func(o *Options) { o.Hub = hub })
	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.RemoteAddr = "[2001:db8:1:2::abcd]:5000"
	h.handler.ServeHTTP(httptest.NewRecorder(), req)
	if want := "2001:db8:1:2::/64"; hub.peer != want {
		t.Fatalf("peer = %q, want %q", hub.peer, want)
	}
}
