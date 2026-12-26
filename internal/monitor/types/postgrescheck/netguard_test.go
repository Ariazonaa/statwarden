package postgrescheck

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sync/atomic"
	"testing"

	"github.com/Ariazonaa/statwarden/internal/domain"
	"github.com/Ariazonaa/statwarden/internal/netguard"
)

// pgx reads a comma in the host as a list of servers to try. The pre-flight
// sees one name that does not resolve and lets it through; only the dial-time
// hook sees the addresses that are really connected to.
func TestTheGuardHoldsForAHostList(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	var accepted atomic.Int32
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_ = conn.Close()
		}
	}()
	netguard.SetEnabled(true)
	t.Cleanup(func() { netguard.SetEnabled(false) })

	cfg := json.RawMessage(fmt.Sprintf(`{"host":"127.0.0.1,127.0.0.1","port":%d,"ssl_mode":"disable"}`,
		ln.Addr().(*net.TCPAddr).Port))
	res, err := (&Checker{}).Check(context.Background(), cfg)
	if err == nil && res.Status != domain.StatusDown {
		t.Errorf("status = %s, want down", res.Status)
	}
	if n := accepted.Load(); n != 0 {
		t.Errorf("%d connection(s) reached a loopback server with the guard on", n)
	}
}
