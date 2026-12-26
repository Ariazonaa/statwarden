package mongocheck

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/Ariazonaa/statwarden/internal/domain"
	"github.com/Ariazonaa/statwarden/internal/netguard"
)

// A host list passes the pre-flight, which sees one unresolvable name, and the
// driver also connects to whatever member addresses the server announces. Only
// the dial-time hook sees those.
func TestTheGuardHoldsForAHostList(t *testing.T) {
	port, accepted := fakeMongo(t)
	netguard.SetEnabled(true)
	t.Cleanup(func() { netguard.SetEnabled(false) })
	cfg := json.RawMessage(fmt.Sprintf(`{"host":"127.0.0.1,127.0.0.1","port":%d,"connect_timeout_seconds":1}`, port))
	res, err := (&Checker{}).Check(context.Background(), cfg)
	if err == nil && res.Status != domain.StatusDown {
		t.Errorf("status = %s, want down", res.Status)
	}
	if n := accepted.Load(); n != 0 {
		t.Errorf("%d connection(s) reached a loopback server with the guard on", n)
	}
}
