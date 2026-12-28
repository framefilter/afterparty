package main

import (
	"net"
	"net/http"
	"testing"
	"time"
)

type fakeConn struct {
	net.Conn
	ip     string
	closed bool
}

func (c *fakeConn) RemoteAddr() net.Addr { return &net.TCPAddr{IP: net.ParseIP(c.ip), Port: 1} }
func (c *fakeConn) Close() error         { c.closed = true; return nil }

// A second window: resting connections of the same address make room, the oldest first; running requests and other
// addresses keep theirs, and the limit stays.
func TestSecondWindowGetsConnections(t *testing.T) {
	tr := newConnTracker(3, 10, time.Hour)
	add := func(ip string, st http.ConnState, age time.Duration) (*fakeConn, *trackedConn) {
		c := &fakeConn{ip: ip}
		tc := tr.admit(c)
		if tc != nil {
			tc.state, tc.since = st, time.Now().Add(-age)
		}
		return c, tc
	}
	other, _ := add("192.0.2.9", http.StateIdle, time.Hour)
	busy, _ := add("192.0.2.1", http.StateActive, time.Hour)
	oldest, _ := add("192.0.2.1", http.StateIdle, time.Minute)
	newer, _ := add("192.0.2.1", http.StateIdle, time.Second)
	if _, tc := add("192.0.2.1", http.StateActive, 0); tc == nil || !oldest.closed || newer.closed || busy.closed || other.closed {
		t.Fatalf("admitted %v; closed: oldest %v, newer %v, busy %v, other address %v", tc != nil, oldest.closed, newer.closed, busy.closed, other.closed)
	}
	if _, tc := add("192.0.2.1", http.StateActive, 0); tc == nil || !newer.closed {
		t.Fatal("second one not admitted")
	}
	if _, tc := add("192.0.2.1", http.StateActive, 0); tc != nil || tr.byIP["192.0.2.1"] != 3 {
		t.Fatalf("limit not kept: %d", tr.byIP["192.0.2.1"])
	}
}
