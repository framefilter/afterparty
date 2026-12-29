package main

import (
	"crypto/tls"
	"io"
	"net"
	"testing"
	"time"
)

// A client that asks again and again but never reads the answers is dropped. Until then it keeps nobody else from
// connecting, and the others still get their messages.
func TestStalledClientDoesNotFreezeCast(t *testing.T) {
	pl = newPlayer("null", func() {})
	devID = deviceID()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{selfSigned()}})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	s := &server{conns: map[*conn]bool{}}
	go s.serve(ln)

	dial := func(ip string) net.Conn {
		c := tls.Client(dialFrom(t, ip, ln.Addr().String()), &tls.Config{InsecureSkipVerify: true})
		c.SetDeadline(time.Now().Add(20 * time.Second))
		if err := c.Handshake(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		if err := writeFrame(c, &castMessage{Source: "s", Dest: "receiver-0", Namespace: nsConnection, Payload: []byte(`{"type":"CONNECT"}`)}); err != nil {
			t.Fatal(err)
		}
		return c
	}
	bad := dial("127.0.0.2")
	waitCount(t, s, 1)
	gone := make(chan struct{})
	go func() { // writes until the server has dropped it
		defer close(gone)
		for writeFrame(bad, &castMessage{Source: "s", Dest: "receiver-0", Namespace: nsReceiver, Payload: []byte(`{"type":"GET_STATUS","requestId":1}`)}) == nil {
		}
	}()
	time.Sleep(700 * time.Millisecond) // its buffers are full by now, the server is waiting to write

	start := time.Now()
	good := dial("127.0.0.3")
	if err := writeFrame(good, &castMessage{Source: "s", Dest: "receiver-0", Namespace: nsHeartbeat, Payload: []byte(`{"type":"PING"}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := readFrame(good); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("a new client waited %v", d)
	}
	go s.broadcast("receiver-0", nsReceiver, map[string]any{"type": "TEST"})
	if _, err := readFrame(good); err != nil && err != io.EOF {
		t.Fatalf("message to all: %v", err)
	}
	select {
	case <-gone:
	case <-time.After(3 * writeWait):
		t.Fatal("the stalled client was not dropped")
	}
	waitCount(t, s, 1)
}
