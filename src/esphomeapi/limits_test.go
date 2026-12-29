package esphomeapi

import (
	"io"
	"log"
	"net"
	"testing"
	"time"
)

func dialFrom(t *testing.T, ip, addr string) net.Conn {
	t.Helper()
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(ip)}}
	c, err := d.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func (s *Server) counts() (unproven, conns int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.unproven), len(s.conns)
}

func waitCounts(t *testing.T, s *Server, unproven, conns int) {
	t.Helper()
	var u, c int
	for i := 0; i < 200; i++ {
		if u, c = s.counts(); u == unproven && c == conns {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%d unproven, %d connections; want %d, %d", u, c, unproven, conns)
}

func closed(c net.Conn) bool {
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, err := c.Read(make([]byte, 1))
	return err == io.EOF
}

func limitServer(t *testing.T, key []byte) (*Server, string) {
	t.Helper()
	s, err := NewServer("test", "00005e005301", key, &nullHandler{})
	if err != nil {
		t.Fatal(err)
	}
	s.Logf = log.New(io.Discard, "", 0).Printf
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go s.Serve(ln)
	return s, ln.Addr().String()
}

type nullHandler struct{}

func (*nullHandler) DeviceInfo() DeviceInfoResponse { return DeviceInfoResponse{} }
func (*nullHandler) Entities() []Message            { return nil }
func (*nullHandler) States() []Message              { return nil }
func (*nullHandler) Handle(*Conn, Message)          {}
func (*nullHandler) Closed(*Conn)                   {}

// A flood of connections that never finish the handshake: the number stays small, Home Assistant with the key gets in
// anyway, and its connections stay, also with more of them than there are places for unproven ones.
func TestFloodKeepsHomeAssistant(t *testing.T) {
	key := make([]byte, 32)
	key[0] = 7
	s, addr := limitServer(t, key)
	var ha []*Client
	for i := 0; i < maxUnproven+4; i++ { // one after another, all from one address
		c, err := Dial(addr, key)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.Send(&PingRequest{})
		if _, _, err := c.Recv(2 * time.Second); err != nil {
			t.Fatal(i, err)
		}
		ha = append(ha, c)
	}
	waitCounts(t, s, 0, len(ha))

	for i := 0; i < 3*maxUnprovenPerA; i++ {
		dialFrom(t, "127.0.0.2", addr)
	}
	waitCounts(t, s, maxUnprovenPerA, len(ha)) // one address gets its share, no more
	first := dialFrom(t, "127.0.0.3", addr)
	waitCounts(t, s, maxUnprovenPerA+1, len(ha))
	for i := 0; i < 60; i++ {
		dialFrom(t, net.IPv4(127, 0, 1, byte(i+1)).String(), addr)
	}
	waitCounts(t, s, maxUnproven, len(ha))
	if !closed(first) {
		t.Fatal("the oldest unproven connection was kept")
	}

	c, err := Dial(addr, key) // while all places are taken
	if err != nil {
		t.Fatalf("Home Assistant kept out: %v", err)
	}
	defer c.Close()
	for i, h := range append(ha, c) {
		if err := h.Send(&PingRequest{}); err != nil {
			t.Fatal(i, err)
		}
		if _, _, err := h.Recv(2 * time.Second); err != nil {
			t.Fatalf("connection %d of Home Assistant was closed: %v", i, err)
		}
	}
}

// A client with the wrong key frees its place at once.
func TestWrongKeyFreesPlace(t *testing.T) {
	key, wrong := make([]byte, 32), make([]byte, 32)
	key[0], wrong[0] = 7, 8
	s, addr := limitServer(t, key)
	for i := 0; i < 3*maxUnproven; i++ {
		if c, err := Dial(addr, wrong); err == nil {
			c.Close()
			t.Fatal("wrong key accepted")
		}
		waitCounts(t, s, 0, 0)
	}
}

// Without a key on the device a finished handshake proves nothing: those connections stay counted.
func TestUnpairedStaysCounted(t *testing.T) {
	s, addr := limitServer(t, nil)
	for i := 0; i < maxUnprovenPerA; i++ {
		c, err := Dial(addr, make([]byte, 32))
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
	}
	waitCounts(t, s, maxUnprovenPerA, maxUnprovenPerA)
	if c, err := Dial(addr, make([]byte, 32)); err == nil {
		c.Close()
		t.Fatal("more than its share")
	}
}

// tap records what the client writes.
type tap struct {
	net.Conn
	sent []byte
}

func (t *tap) Write(b []byte) (int, error) { t.sent = append(t.sent, b...); return t.Conn.Write(b) }

// Someone who recorded a handshake of Home Assistant sends it again: the speaker answers, but without the key no
// message follows. Such connections stay counted.
func TestReplayedHandshakeStaysCounted(t *testing.T) {
	key := make([]byte, 32)
	key[0] = 7
	s, addr := limitServer(t, key)
	nc := dialFrom(t, "127.0.0.1", addr)
	rec := &tap{Conn: nc}
	c := &Client{nc: rec}
	if err := c.handshake(key); err != nil {
		t.Fatal(err)
	}
	c.Close()
	waitCounts(t, s, 0, 0)
	for i := 0; i < 3*maxUnprovenPerA; i++ {
		dialFrom(t, "127.0.0.2", addr).Write(rec.sent)
	}
	waitCounts(t, s, maxUnprovenPerA, maxUnprovenPerA) // handshake accepted, still counted
}
