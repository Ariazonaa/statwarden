package dockercheck

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ariazonaa/statwarden/internal/domain"
	"github.com/Ariazonaa/statwarden/internal/netguard"
)

// Two targets the pre-flight never sees: the local socket used when the config
// names no endpoint at all, and wherever a TCP endpoint redirects to.
func TestTheGuardHoldsWhenConnecting(t *testing.T) {
	srv := httptest.NewServer(inspectHandler("running", "", 200))
	defer srv.Close()
	netguard.SetEnabled(true)
	t.Cleanup(func() { netguard.SetEnabled(false) })

	for _, cfg := range []json.RawMessage{
		json.RawMessage(`{"container":"web"}`),
		json.RawMessage(`{"container":"web","endpoint":"` + srv.URL + `"}`),
	} {
		res, err := (&Checker{}).Check(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		if res.Status != domain.StatusDown || !strings.Contains(res.Message, "BLOCK_PRIVATE_TARGETS") {
			t.Errorf("%s = %s (%s), want down naming the guard", cfg, res.Status, res.Message)
		}
	}
}
