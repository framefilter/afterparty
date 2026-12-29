package main

import (
	"context"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// Verbindungen der Weboberfläche: höchstens webConnsPerIP je Adresse und webConnsMax insgesamt. Ist alles belegt, muss
// die älteste ruhende oder noch nicht angemeldete Verbindung weichen, nicht die neue: wer viele Verbindungen offen
// hält, sperrt so niemanden aus. An der Grenze je Adresse weicht eine ruhende derselben Adresse (ein Browserfenster
// hält bis zu 6: ein zweites bekäme sonst keine). Ruhende Verbindungen ohne Anmeldung schließt ein Aufräumen nach preAuthIdle.
const (
	webConnsPerIP = 8
	webConnsMax   = 64
	preAuthIdle   = 10 * time.Second
)

type connTracker struct {
	mu    sync.Mutex
	perIP int
	max   int
	idle  time.Duration
	conns map[*trackedConn]struct{}
	byIP  map[string]int
}

type trackedConn struct {
	net.Conn
	t      *connTracker
	ip     string
	state  http.ConnState // t.mu
	since  time.Time      // t.mu: Annahme oder letzter Zustandswechsel
	authed atomic.Bool    // eine Anfrage darauf war angemeldet (Sitzung oder Schlüssel)
}

func newConnTracker(perIP, max int, idle time.Duration) *connTracker {
	return &connTracker{perIP: perIP, max: max, idle: idle, conns: map[*trackedConn]struct{}{}, byIP: map[string]int{}}
}

type trackedListener struct {
	net.Listener
	t    *connTracker
	done chan struct{}
	once sync.Once
}

// listen: ln mit diesen Grenzen; räumt ruhende Verbindungen ohne Anmeldung auf, bis ln geschlossen ist.
func (t *connTracker) listen(ln net.Listener) net.Listener {
	l := &trackedListener{Listener: ln, t: t, done: make(chan struct{})}
	go func() {
		tick := time.NewTicker(t.idle / 2)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				t.reap(time.Now())
			case <-l.done:
				return
			}
		}
	}()
	return l
}

func (l *trackedListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return l.Listener.Close()
}

func (l *trackedListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if tc := l.t.admit(c); tc != nil {
			return tc, nil
		}
		c.Close()
	}
}

// admit: die neue Verbindung, wenn ihre Adresse noch Platz hat oder eine ruhende hergibt; bei voller Gesamtzahl weicht die älteste ruhende oder
// nicht angemeldete. nil: abgewiesen.
func (t *connTracker) admit(c net.Conn) *trackedConn {
	ip := remoteIP(c)
	t.mu.Lock()
	var victim *trackedConn
	if t.byIP[ip] >= t.perIP {
		if victim = t.restingLocked(ip); victim == nil {
			t.mu.Unlock()
			return nil
		}
		t.removeLocked(victim)
	} else if len(t.conns) >= t.max {
		if victim = t.evictableLocked(); victim == nil {
			t.mu.Unlock()
			return nil
		}
		t.removeLocked(victim)
	}
	tc := &trackedConn{Conn: c, t: t, ip: ip, state: http.StateNew, since: time.Now()}
	t.conns[tc] = struct{}{}
	t.byIP[ip]++
	t.mu.Unlock()
	if victim != nil {
		victim.Conn.Close()
	}
	return tc
}

// evictableLocked: die älteste Verbindung, die ruht (neu oder zwischen Anfragen) oder nicht angemeldet ist.
func (t *connTracker) evictableLocked() *trackedConn {
	var best *trackedConn
	for c := range t.conns {
		ok := c.state == http.StateNew || c.state == http.StateIdle || !c.authed.Load()
		if ok && (best == nil || c.since.Before(best.since)) {
			best = c
		}
	}
	return best
}

// restingLocked: the longest resting connection of this address (between two requests), never one with a request running.
func (t *connTracker) restingLocked(ip string) *trackedConn {
	var best *trackedConn
	for c := range t.conns {
		if c.ip == ip && c.state == http.StateIdle && (best == nil || c.since.Before(best.since)) {
			best = c
		}
	}
	return best
}

func (t *connTracker) removeLocked(c *trackedConn) {
	if _, ok := t.conns[c]; !ok {
		return
	}
	delete(t.conns, c)
	if t.byIP[c.ip]--; t.byIP[c.ip] <= 0 {
		delete(t.byIP, c.ip)
	}
}

// closeAll trennt alle (Weboberfläche ausgeschaltet).
func (t *connTracker) closeAll() {
	t.mu.Lock()
	var all []*trackedConn
	for c := range t.conns {
		all = append(all, c)
	}
	t.mu.Unlock()
	for _, c := range all {
		c.Close()
	}
}

// reap schließt Verbindungen ohne Anmeldung, die länger als t.idle ruhen.
func (t *connTracker) reap(now time.Time) {
	var old []*trackedConn
	t.mu.Lock()
	for c := range t.conns {
		if !c.authed.Load() && (c.state == http.StateNew || c.state == http.StateIdle) && now.Sub(c.since) > t.idle {
			t.removeLocked(c)
			old = append(old, c)
		}
	}
	t.mu.Unlock()
	for _, c := range old {
		c.Conn.Close()
	}
}

func (c *trackedConn) Close() error {
	c.t.mu.Lock()
	c.t.removeLocked(c)
	c.t.mu.Unlock()
	return c.Conn.Close()
}

func (t *connTracker) connState(c net.Conn, s http.ConnState) {
	if tc := unwrapTracked(c); tc != nil {
		t.mu.Lock()
		tc.state, tc.since = s, time.Now()
		t.mu.Unlock()
	}
}

type trackedConnKey struct{}

func (t *connTracker) connContext(ctx context.Context, c net.Conn) context.Context {
	if tc := unwrapTracked(c); tc != nil {
		return context.WithValue(ctx, trackedConnKey{}, tc)
	}
	return ctx
}

// markAuthed: die Verbindung der Anfrage gehört einer Anmeldung (weicht dann nur, wenn sie ruht).
func markAuthed(r *http.Request) {
	if tc, ok := r.Context().Value(trackedConnKey{}).(*trackedConn); ok {
		tc.authed.Store(true)
	}
}

// unwrapTracked findet die gezählte Verbindung unter TLS und der Weiche von tls_sniff.go.
func unwrapTracked(c net.Conn) *trackedConn {
	for range 4 {
		switch v := c.(type) {
		case *trackedConn:
			return v
		case *sniffConn:
			c = v.Conn
		case interface{ NetConn() net.Conn }:
			c = v.NetConn()
		default:
			return nil
		}
	}
	return nil
}

func remoteIP(c net.Conn) string {
	h, _, err := net.SplitHostPort(c.RemoteAddr().String())
	if err != nil {
		return c.RemoteAddr().String()
	}
	return h
}
