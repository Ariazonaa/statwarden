package grpccheck

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	"google.golang.org/grpc/health/grpc_health_v1"

	"github.com/Ariazonaa/statwarden/internal/domain"
	"github.com/Ariazonaa/statwarden/internal/netguard"
)

// gRPC targets may name a resolver ("dns:host:port", "passthrough:host:port").
// The pre-flight takes such a target for a host name that does not resolve and
// lets it through; gRPC then dials the address behind it.
func TestTheGuardHoldsForEveryTargetForm(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	grpc_health_v1.RegisterHealthServer(srv, health.NewServer())
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(srv.Stop)
	port := ln.Addr().(*net.TCPAddr).Port

	for _, format := range []string{"dns:127.0.0.1:%d", "passthrough:127.0.0.1:%d", "127.0.0.1:%d"} {
		target := fmt.Sprintf(format, port)
		cfg := json.RawMessage(fmt.Sprintf(`{"target":%q}`, target))
		check := func() domain.CheckResult {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			res, err := (&Checker{}).Check(ctx, cfg)
			if err != nil {
				t.Fatal(err)
			}
			return res
		}
		if res := check(); res.Status != domain.StatusUp {
			t.Fatalf("%s with the guard off = %s (%s), want up", target, res.Status, res.Message)
		}
		netguard.SetEnabled(true)
		res := check()
		netguard.SetEnabled(false)
		if res.Status != domain.StatusDown || !strings.Contains(res.Message, "BLOCK_PRIVATE_TARGETS") {
			t.Errorf("%s with the guard on = %s (%s), want down naming the guard", target, res.Status, res.Message)
		}
	}
}
