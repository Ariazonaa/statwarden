package snmpcheck

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"testing"
	"time"

	"github.com/gosnmp/gosnmp"

	"github.com/Ariazonaa/statwarden/internal/domain"
	"github.com/Ariazonaa/statwarden/internal/monitor/registry"
)

func mustCfg(t *testing.T, c Config) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func f64(v float64) *float64 { return &v }

// fakeSession returns canned PDUs (or a connect/get error) without any network.
type fakeSession struct {
	pdus   []gosnmp.SnmpPDU
	getErr error
}

func (s *fakeSession) Get([]string) (*gosnmp.SnmpPacket, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	return &gosnmp.SnmpPacket{Variables: s.pdus}, nil
}
func (s *fakeSession) Close() error { return nil }

// withSession builds a Checker whose factory yields the given session.
func withSession(sess session, factoryErr error) *Checker {
	return &Checker{newSession: func(context.Context, Config) (session, error) {
		if factoryErr != nil {
			return nil, factoryErr
		}
		return sess, nil
	}}
}

func pdu(value any, typ gosnmp.Asn1BER) gosnmp.SnmpPDU {
	return gosnmp.SnmpPDU{Name: ".1.3.6.1.2.1.1.3.0", Type: typ, Value: value}
}

func TestRegistration(t *testing.T) {
	c, ok := registry.Get(TypeName)
	if !ok {
		t.Fatal("snmp checker not self-registered")
	}
	td, ok := c.(registry.TimeoutDefaulter)
	if !ok || td.DefaultTimeout() <= 0 {
		t.Fatal("snmp checker must provide a positive default timeout")
	}
}

func TestCheckExpectedValue(t *testing.T) {
	base := Config{Host: "dev", Community: "public", OID: "1.3.6.1.2.1.1.5.0"}

	t.Run("string match", func(t *testing.T) {
		base.ExpectedValue = "switch01"
		ch := withSession(&fakeSession{pdus: []gosnmp.SnmpPDU{pdu([]byte("switch01"), gosnmp.OctetString)}}, nil)
		res, _ := ch.Check(context.Background(), mustCfg(t, base))
		if res.Status != domain.StatusUp {
			t.Fatalf("status = %s (%s), want up", res.Status, res.Message)
		}
	})
	t.Run("string mismatch", func(t *testing.T) {
		base.ExpectedValue = "switch01"
		ch := withSession(&fakeSession{pdus: []gosnmp.SnmpPDU{pdu([]byte("router07"), gosnmp.OctetString)}}, nil)
		res, _ := ch.Check(context.Background(), mustCfg(t, base))
		if res.Status != domain.StatusDown {
			t.Fatalf("status = %s (%s), want down", res.Status, res.Message)
		}
	})
}

func TestCheckNumericThreshold(t *testing.T) {
	tests := []struct {
		name     string
		operator string
		thresh   float64
		value    any
		typ      gosnmp.Asn1BER
		want     domain.MonitorStatus
	}{
		{"gt pass", ">", 80, 42, gosnmp.Integer, domain.StatusDown},
		{"lt pass", "<", 80, uint(42), gosnmp.Gauge32, domain.StatusUp},
		{"gte boundary", ">=", 42, 42, gosnmp.Integer, domain.StatusUp},
		{"counter64 big int", "<", 1e9, big.NewInt(5), gosnmp.Counter64, domain.StatusUp},
		{"eq pass", "==", 1, 1, gosnmp.Integer, domain.StatusUp},
		{"ne pass", "!=", 0, 5, gosnmp.Integer, domain.StatusUp},
		{"numeric octet string", ">", 10, []byte("15"), gosnmp.OctetString, domain.StatusUp},
		{"non numeric octet string", ">", 10, []byte("up"), gosnmp.OctetString, domain.StatusDown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{Host: "dev", Community: "public", OID: "1.3.6.1.2.1.2.2.1.10.1", Operator: tt.operator, Threshold: f64(tt.thresh)}
			ch := withSession(&fakeSession{pdus: []gosnmp.SnmpPDU{pdu(tt.value, tt.typ)}}, nil)
			res, err := ch.Check(context.Background(), mustCfg(t, cfg))
			if err != nil {
				t.Fatalf("Check() error = %v", err)
			}
			if res.Status != tt.want {
				t.Fatalf("status = %s (%s), want %s", res.Status, res.Message, tt.want)
			}
			if len(res.Extra) == 0 {
				t.Fatal("OID value should be attached as Extra")
			}
		})
	}
}

func TestCheckPresenceOnly(t *testing.T) {
	cfg := Config{Host: "dev", Community: "public", OID: "1.3.6.1.2.1.1.3.0"}
	ch := withSession(&fakeSession{pdus: []gosnmp.SnmpPDU{pdu(uint32(12345), gosnmp.TimeTicks)}}, nil)
	res, _ := ch.Check(context.Background(), mustCfg(t, cfg))
	if res.Status != domain.StatusUp {
		t.Fatalf("status = %s (%s), want up when OID merely present", res.Status, res.Message)
	}
}

func TestCheckMissingOID(t *testing.T) {
	cfg := Config{Host: "dev", Community: "public", OID: "1.3.6.1.2.1.99.0"}
	ch := withSession(&fakeSession{pdus: []gosnmp.SnmpPDU{pdu(nil, gosnmp.NoSuchObject)}}, nil)
	res, _ := ch.Check(context.Background(), mustCfg(t, cfg))
	if res.Status != domain.StatusDown {
		t.Fatalf("status = %s (%s), want down for NoSuchObject", res.Status, res.Message)
	}
}

func TestCheckConnectAndGetErrors(t *testing.T) {
	cfg := Config{Host: "dev", Community: "public", OID: "1.3.6.1.2.1.1.3.0"}

	t.Run("connect failure", func(t *testing.T) {
		ch := withSession(nil, errors.New("snmp: connect dev: timeout"))
		res, err := ch.Check(context.Background(), mustCfg(t, cfg))
		if err != nil {
			t.Fatalf("connect failures must be DOWN results; got %v", err)
		}
		if res.Status != domain.StatusDown || res.Message == "" {
			t.Fatalf("res = %+v, want down with message", res)
		}
	})
	t.Run("get failure", func(t *testing.T) {
		ch := withSession(&fakeSession{getErr: errors.New("request timeout")}, nil)
		res, err := ch.Check(context.Background(), mustCfg(t, cfg))
		if err != nil {
			t.Fatalf("get failures must be DOWN results; got %v", err)
		}
		if res.Status != domain.StatusDown {
			t.Fatalf("res = %+v, want down", res)
		}
	})
}

func TestNormalizeOID(t *testing.T) {
	if got := normalizeOID("1.3.6.1"); got != ".1.3.6.1" {
		t.Fatalf("normalizeOID = %q, want leading dot", got)
	}
	if got := normalizeOID(".1.3.6.1"); got != ".1.3.6.1" {
		t.Fatalf("normalizeOID = %q, want unchanged", got)
	}
}

func TestCheckRejectsInvalidConfig(t *testing.T) {
	var ch Checker
	if _, err := ch.Check(context.Background(), json.RawMessage(`{"host":"h","oid":"1.2","version":"2c"}`)); err == nil {
		t.Fatal("Check must reject v2c config without community")
	}
}

// silentAgent is a loopback UDP socket that reads requests and never answers.
func silentAgent(t *testing.T) (host string, port int) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			if _, _, err := pc.ReadFrom(buf); err != nil {
				return
			}
		}
	}()
	addr := pc.LocalAddr().(*net.UDPAddr)
	return addr.IP.String(), addr.Port
}

// gosnmp's Timeout is per attempt and Retries adds attempts, so handing it the
// check's whole remaining time with one retry let a silent agent hold the check
// for twice its timeout. The attempts together must fit the deadline.
func TestDialSessionFitsAllAttemptsIntoTheDeadline(t *testing.T) {
	host, port := silentAgent(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	sess, err := dialSession(ctx, Config{Host: host, Port: port, Community: "public", OID: "1.3.6.1.2.1.1.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	g := sess.(*liveSession).GoSNMP
	if total := g.Timeout * time.Duration(g.Retries+1); total > 4*time.Second {
		t.Fatalf("%d attempts × %s = %s, want at most the 4s deadline", g.Retries+1, g.Timeout, total)
	}
}

// Cancelling the check (the engine shutting down) must end a request that is
// waiting for an agent that never answers, not leave it to its timeout.
func TestCheckHonoursContextCancel(t *testing.T) {
	host, port := silentAgent(t)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)

	start := time.Now()
	var ch Checker
	res, err := ch.Check(ctx, mustCfg(t, Config{Host: host, Port: port, Community: "public", OID: "1.3.6.1.2.1.1.1.0"}))
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if res.Status != domain.StatusDown {
		t.Fatalf("status = %s, want down", res.Status)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("Check returned %s after its context was cancelled, want promptly", d)
	}
}

// An OpaqueFloat or OpaqueDouble (load averages, temperatures) is not an
// integer. It was rendered through gosnmp.ToBigInt, which answers 0 for every
// type it does not know: the reading was shown as 0, and an expected value of
// "0" passed whatever the device said.
func TestFloatReadingsAreNotReportedAsZero(t *testing.T) {
	for _, p := range []gosnmp.SnmpPDU{pdu(float32(1.5), gosnmp.OpaqueFloat), pdu(float64(1.5), gosnmp.OpaqueDouble)} {
		status, msg, _ := assess(Config{OID: ".1.3", ExpectedValue: "0"}, p)
		if status != domain.StatusDown {
			t.Errorf("%T 1.5 against expected 0 = %s (%s), want down", p.Value, status, msg)
		}
		status, msg, _ = assess(Config{OID: ".1.3", ExpectedValue: "1.5"}, p)
		if status != domain.StatusUp {
			t.Errorf("%T 1.5 against expected 1.5 = %s (%s), want up", p.Value, status, msg)
		}
	}
	// The shortest form of the value the device sent, not of its float64 widening.
	if got := pduString(pdu(float32(0.1), gosnmp.OpaqueFloat)); got != "0.1" {
		t.Errorf("float32 0.1 = %q, want 0.1", got)
	}
}
