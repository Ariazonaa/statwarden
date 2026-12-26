package redischeck

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Ariazonaa/statwarden/internal/domain"
)

// slowRedis answers every command with a RESP error after delay, except PING,
// which gets its PONG. That is all a client needs from an old server.
func slowRedis(t *testing.T, delay time.Duration) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				r := bufio.NewReader(conn)
				for {
					var n int
					if _, err := fmt.Fscanf(r, "*%d\r\n", &n); err != nil {
						return
					}
					var name string
					for i := range n {
						if _, err := r.ReadString('\n'); err != nil { // $len
							return
						}
						arg, err := r.ReadString('\n')
						if err != nil {
							return
						}
						if i == 0 {
							name = strings.ToUpper(strings.TrimSpace(arg))
						}
					}
					reply := "-ERR unknown command\r\n"
					if name == "PING" {
						time.Sleep(delay)
						reply = "+PONG\r\n"
					}
					if _, err := conn.Write([]byte(reply)); err != nil {
						return
					}
				}
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func checkPort(t *testing.T, port int, timeout time.Duration) (domain.CheckResult, time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	start := time.Now()
	res, err := (&Checker{}).Check(ctx, json.RawMessage(fmt.Sprintf(`{"host":"127.0.0.1","port":%d}`, port)))
	if err != nil {
		t.Fatal(err)
	}
	return res, time.Since(start)
}

// go-redis ignores the context for reads unless told otherwise and applies its
// own socket timeout: a server that accepts and says nothing held the check for
// that long, whatever timeout the monitor had.
func TestASilentServerEndsWithTheCheckTimeout(t *testing.T) {
	res, took := checkPort(t, slowRedis(t, time.Minute), 300*time.Millisecond)
	if res.Status != domain.StatusDown {
		t.Fatalf("status = %s, want down", res.Status)
	}
	if took > 2*time.Second {
		t.Fatalf("a check with a 300ms timeout took %s", took)
	}
}

// And the other way round: a server slower than that built-in timeout is up as
// long as it answers within the one the operator allowed.
func TestTheSocketTimeoutFollowsTheConfiguredOne(t *testing.T) {
	opts := Config{Host: "cache.example.test", ConnectTimeoutSeconds: 30}.options()
	if opts.ReadTimeout != 30*time.Second || opts.WriteTimeout != 30*time.Second {
		t.Fatalf("socket timeouts = %s/%s, want the configured 30s", opts.ReadTimeout, opts.WriteTimeout)
	}
}
