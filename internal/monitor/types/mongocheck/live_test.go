package mongocheck

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/Ariazonaa/statwarden/internal/domain"
)

// fakeMongo is a standalone server that answers the handshake and ping and
// nothing else: endSessions, which the driver sends on disconnect, is met with
// silence. It counts the connections it accepted.
func fakeMongo(t *testing.T) (port int, accepted *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	accepted = new(atomic.Int32)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			go serveMongo(conn)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, accepted
}

const (
	opReply = 1
	opQuery = 2004
	opMsg   = 2013
)

func serveMongo(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	for {
		var head [16]byte
		if _, err := io.ReadFull(conn, head[:]); err != nil {
			return
		}
		body := make([]byte, binary.LittleEndian.Uint32(head[0:])-16)
		if _, err := io.ReadFull(conn, body); err != nil {
			return
		}
		requestID, op := binary.LittleEndian.Uint32(head[4:]), binary.LittleEndian.Uint32(head[12:])

		reply := bson.D{{Key: "ok", Value: 1.0}}
		hello := bson.D{
			{Key: "ismaster", Value: true}, {Key: "isWritablePrimary", Value: true}, {Key: "helloOk", Value: true},
			{Key: "maxBsonObjectSize", Value: 16777216}, {Key: "maxMessageSizeBytes", Value: 48000000},
			{Key: "maxWriteBatchSize", Value: 100000}, {Key: "logicalSessionTimeoutMinutes", Value: 30},
			{Key: "minWireVersion", Value: 0}, {Key: "maxWireVersion", Value: 21}, {Key: "ok", Value: 1.0},
		}
		var out []byte
		switch op {
		case opQuery: // the legacy hello a fresh connection opens with
			doc, _ := bson.Marshal(hello)
			out = append(make([]byte, 20), doc...) // flags, cursor, start, count
			binary.LittleEndian.PutUint32(out[16:], 1)
			op = opReply
		case opMsg:
			var cmd bson.D
			if bson.Unmarshal(body[5:], &cmd) != nil || len(cmd) == 0 {
				return
			}
			switch cmd[0].Key {
			case "hello", "isMaster", "ismaster":
				reply = hello
			case "ping":
			default:
				continue
			}
			doc, _ := bson.Marshal(reply)
			out = append(make([]byte, 5), doc...) // flags, section kind 0
		default:
			return
		}
		msg := make([]byte, 16, 16+len(out))
		binary.LittleEndian.PutUint32(msg[0:], uint32(16+len(out)))
		binary.LittleEndian.PutUint32(msg[8:], requestID)
		binary.LittleEndian.PutUint32(msg[12:], op)
		if _, err := conn.Write(append(msg, out...)); err != nil {
			return
		}
	}
}

// Disconnect ends the server session first, and did so without any time limit:
// a server that answered the ping and then went silent held the check — and
// with it the monitor, which is not rescheduled until its check returns —
// forever.
func TestDisconnectIsBounded(t *testing.T) {
	old := disconnectTimeout
	disconnectTimeout = 200 * time.Millisecond
	t.Cleanup(func() { disconnectTimeout = old })

	port, _ := fakeMongo(t)
	done := make(chan domain.CheckResult, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		res, _ := (&Checker{}).Check(ctx, json.RawMessage(fmt.Sprintf(`{"host":"127.0.0.1","port":%d}`, port)))
		done <- res
	}()
	select {
	case res := <-done:
		if res.Status != domain.StatusUp {
			t.Fatalf("status = %s (%s), want up", res.Status, res.Message)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("the check did not return after its 2s timeout")
	}
}
