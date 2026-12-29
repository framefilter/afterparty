package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func loginReq(l *loginState, ip, pw string) int {
	r := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"`+pw+`"}`))
	r.RemoteAddr = ip + ":40000"
	rw := httptest.NewRecorder()
	l.login(rw, r)
	return rw.Code
}

// SEC-7: Gleichzeitige Versuche zählen alle, bevor geprüft wird: von einer Adresse kommen höchstens maxFailures
// Rateversuche durch, auch wenn sie alle auf einmal kommen.
func TestLoginConcurrentGuessesCounted(t *testing.T) {
	noGuessBrake(t)
	l := newLoginState(hashPassword("richtig-123"))
	var mu sync.Mutex
	codes := map[int]int{}
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := loginReq(l, "192.0.2.7", "falsch")
			mu.Lock()
			codes[c]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if codes[401] > maxFailures {
		t.Fatalf("%d Rateversuche geprüft (höchstens %d): %v", codes[401], maxFailures, codes)
	}
}

// noGuessBrake: Tests ohne gemeinsame Bremse und ohne Pause nach Fehlversuchen.
func noGuessBrake(t *testing.T) {
	og, os, od := guessBrake, strictBrake, failDelay
	guessBrake, strictBrake, failDelay = &brake{}, &brake{}, 0
	t.Cleanup(func() { guessBrake, strictBrake, failDelay = og, os, od })
}

// SEC-7: Die Liste der Fehlversuche wächst nicht ohne Grenze; wer viele Adressen durchprobiert, löscht damit keine
// Sperre (auch nicht die eigene). Adressen ohne Platz teilen sich den Eintrag overflowKey, der nur bremst: der
// Besitzer kommt von einer neuen Adresse hinein.
func TestLoginFailuresBounded(t *testing.T) {
	noGuessBrake(t)
	l := newLoginState("")
	l.verify = func(pw, _ string) bool { return pw == "richtig-123" } // schnell; PBKDF2 ist hier nicht Thema
	for i := 0; i < maxFailures; i++ {
		loginReq(l, "192.0.2.66", "falsch")
	}
	// wechselnde Adressen, jede bis zur eigenen Sperre: die Liste läuft voll gesperrter Einträge
	for i := 0; i < maxFailEntries+100; i++ {
		for j := 0; j < maxFailures; j++ {
			loginReq(l, fmt.Sprintf("10.%d.%d.1", i/250, i%250), "falsch")
		}
	}
	if len(l.fails) > maxFailEntries+1 {
		t.Fatalf("%d Einträge", len(l.fails))
	}
	if c := loginReq(l, "192.0.2.66", "richtig-123"); c != 429 {
		t.Fatalf("Sperre durch wechselnde Adressen gelöscht: %d", c)
	}
	if c := loginReq(l, "192.0.2.10", "richtig-123"); c != 200 {
		t.Fatalf("Besitzer von einer neuen Adresse bei voller Liste: %d", c)
	}
	if loginKey("2001:db8:0:1::1") != loginKey("2001:db8:0:ff::2") || loginKey("2001:db8:0:100::1") == loginKey("2001:db8::1") {
		t.Fatalf("IPv6 je /56: %s", loginKey("2001:db8:0:1::1"))
	}
}

// saturate füllt die Liste mit gesperrten Einträgen.
func saturate(l *loginState) {
	for i := 0; i < maxFailEntries; i++ {
		l.fails[fmt.Sprintf("x%d", i)] = &failure{until: time.Now().Add(time.Hour)}
	}
}

// SEC-7: overflowKey zählt, sperrt aber nie: auch nach vielen Fehlversuchen kein 429, jede Prüfung geht über die
// strengere Bremse, und ein richtiges Passwort kommt durch.
func TestLoginOverflowBrakesOnly(t *testing.T) {
	noGuessBrake(t)
	var braked int
	sleepFn = func(time.Duration) { braked++ }
	t.Cleanup(func() { sleepFn = time.Sleep })
	l := newLoginState("")
	l.verify = func(pw, _ string) bool { return pw == "richtig-123" }
	saturate(l)
	for i := 0; i < 3*maxFailures; i++ {
		if c := loginReq(l, fmt.Sprintf("10.2.%d.1", i), "falsch"); c != 401 {
			t.Fatalf("Versuch %d: %d (overflow darf nicht sperren)", i, c)
		}
	}
	if f := l.fails[overflowKey]; f == nil || f.n != 3*maxFailures || !f.until.IsZero() {
		t.Fatalf("overflow: %+v", f)
	}
	if c := loginReq(l, "198.51.100.99", "richtig-123"); c != 200 {
		t.Fatalf("richtiges Passwort über overflow: %d", c)
	}
	if braked != 3*maxFailures+1 {
		t.Fatalf("%d von %d Prüfungen über die strengere Bremse", braked, 3*maxFailures+1)
	}
}

// SEC-7: Über alle Adressen bremst eine gemeinsame Grenze die Prüfungen (warten statt abweisen).
func TestLoginGuessBrake(t *testing.T) {
	b := &brake{interval: 100 * time.Millisecond, burst: 2}
	now := time.Now()
	var waits []time.Duration
	for i := 0; i < 5; i++ {
		waits = append(waits, b.wait(now))
	}
	if waits[0] != 0 || waits[1] != 0 || waits[2] != 0 || waits[3] != 100*time.Millisecond || waits[4] != 200*time.Millisecond {
		t.Fatalf("Wartezeiten %v", waits)
	}
}

// SEC-7: Ist die Liste voller Sperren, reserviert eine Flut über overflowKey höchstens 3 Plätze der strengeren Bremse
// (30 s im Voraus); alle weiteren bekommen sofort 429 mit Retry-After, ohne dass die Bremse weiter vorrückt.
func TestLoginSaturatedStrictBrake(t *testing.T) {
	noGuessBrake(t)
	strictBrake = &brake{interval: 10 * time.Second}
	base := time.Now()
	var checks int
	nowFn = func() time.Time { return base }
	sleepFn = func(time.Duration) {}
	t.Cleanup(func() { sleepFn, nowFn = time.Sleep, time.Now })
	l := newLoginState("")
	l.verify = func(pw, _ string) bool { checks++; return pw == "richtig-123" }
	saturate(l)
	codes := map[int]int{}
	for i := 0; i < 100; i++ {
		r := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"falsch"}`))
		r.RemoteAddr = fmt.Sprintf("10.1.%d.1:40000", i)
		rw := httptest.NewRecorder()
		l.login(rw, r)
		codes[rw.Code]++
		if rw.Code == 429 && rw.Header().Get("Retry-After") == "" {
			t.Fatal("429 ohne Retry-After")
		}
	}
	if checks > 3 || codes[401] > 3 || codes[429] != 100-codes[401] {
		t.Fatalf("%d Prüfungen, Antworten %v", checks, codes)
	}
	if ahead := strictBrake.next.Sub(base); ahead > strictAhead {
		t.Fatalf("Bremse %v im Voraus (höchstens %v)", ahead, strictAhead)
	}
}

// SEC-7: Die Server haben Fristen für das Lesen und für ruhende Verbindungen.
func TestWebServerLimits(t *testing.T) {
	s := newWebHTTPServer(http.NotFoundHandler(), newConnTracker(1, 1, time.Second))
	if s.ReadHeaderTimeout == 0 || s.ReadTimeout == 0 || s.IdleTimeout == 0 || s.ConnState == nil || s.ConnContext == nil {
		t.Fatalf("Fristen: %+v", s)
	}
}

// dialFrom: Verbindung von einer eigenen Loopback-Adresse (127.0.0.x), wie ein anderes Gerät im Netz.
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

// serverClosed: der Server hat die Verbindung geschlossen (EOF statt Zeitablauf).
func serverClosed(c net.Conn) bool {
	c.SetReadDeadline(time.Now().Add(time.Second))
	_, err := c.Read(make([]byte, 1))
	var ne net.Error
	return err != nil && !(errors.As(err, &ne) && ne.Timeout())
}

// SEC-7: Eine Adresse, die ihre Grenze ausschöpft, sperrt keine andere aus; ist alles belegt, weicht die älteste
// ruhende oder nicht angemeldete Verbindung, nie eine angemeldete, die gerade arbeitet.
func TestWebConnLimitsPerIP(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	tr := newConnTracker(2, 3, time.Hour)
	lim := &trackedListener{Listener: ln, t: tr}
	defer ln.Close()
	acc := make(chan *trackedConn, 10)
	go func() {
		for {
			c, err := lim.Accept()
			if err != nil {
				return
			}
			acc <- c.(*trackedConn)
		}
	}()
	addr := ln.Addr().String()
	a1 := dialFrom(t, "127.0.0.2", addr)
	s1 := <-acc
	dialFrom(t, "127.0.0.2", addr)
	s2 := <-acc
	a3 := dialFrom(t, "127.0.0.2", addr)
	if !serverClosed(a3) {
		t.Fatal("dritte Verbindung derselben Adresse angenommen (Grenze 2)")
	}
	dialFrom(t, "127.0.0.3", addr)
	<-acc // andere Adresse: angenommen, obwohl 127.0.0.2 seine Grenze hält

	// alles belegt (3): s2 angemeldet und aktiv, s1 ohne Anmeldung und älter -> s1 weicht
	s2.authed.Store(true)
	tr.connState(s2, http.StateActive)
	time.Sleep(10 * time.Millisecond)
	dialFrom(t, "127.0.0.4", addr)
	select {
	case <-acc:
	case <-time.After(2 * time.Second):
		t.Fatal("neue Adresse bei voller Gesamtzahl abgewiesen")
	}
	if !serverClosed(a1) {
		t.Fatal("älteste nicht angemeldete Verbindung nicht geschlossen")
	}
	tr.mu.Lock()
	_, still := tr.conns[s2]
	tr.mu.Unlock()
	if !still || s1 == s2 {
		t.Fatal("angemeldete, aktive Verbindung verdrängt")
	}
	// Aufräumen: ruhende ohne Anmeldung nach der Frist, angemeldete bleiben
	tr.reap(time.Now().Add(2 * time.Hour))
	tr.mu.Lock()
	n := len(tr.conns)
	_, still = tr.conns[s2]
	tr.mu.Unlock()
	if n != 1 || !still {
		t.Fatalf("nach dem Aufräumen %d Verbindungen", n)
	}
}

// A flood from many addresses: the queue for a check stays short, the rest gets 429 at once, and an attempt nobody
// checked does not count, so the owner is not locked out by it.
func TestLoginQueueBounded(t *testing.T) {
	noGuessBrake(t)
	now := time.Now()
	on, os := nowFn, sleepFn
	nowFn, sleepFn = func() time.Time { return now }, func(time.Duration) {}
	t.Cleanup(func() { nowFn, sleepFn = on, os })
	guessBrake = &brake{interval: time.Second, burst: 10}
	l := newLoginState("")
	checked := 0
	l.verify = func(pw, _ string) bool { checked++; return pw == "right-123" }
	for i := 0; i < 200; i++ {
		loginReq(l, fmt.Sprintf("192.0.2.%d", i+1), "wrong")
	}
	if want := 10 + int(guessAhead/time.Second); checked != want {
		t.Fatalf("%d checked, want %d", checked, want)
	}
	for i := 0; i < 3*maxFailures; i++ {
		if c := loginReq(l, "198.51.100.1", "right-123"); c != 429 {
			t.Fatalf("full queue: %d", c)
		}
	}
	now = now.Add(2 * time.Second)
	if c := loginReq(l, "198.51.100.1", "right-123"); c != 200 {
		t.Fatalf("owner locked out by attempts nobody checked: %d", c)
	}
}

// uncount also takes back the attempt that set the lock, but not the earlier ones.
func TestLoginUncountLock(t *testing.T) {
	l := newLoginState("x")
	var f *failure
	for i := 0; i < maxFailures; i++ {
		f, _, _, _ = l.admit("192.0.2.1")
	}
	l.uncount(f)
	if f, _, _, _ = l.admit("192.0.2.1"); f == nil {
		t.Fatal("still locked")
	}
	if g, _, _, _ := l.admit("192.0.2.1"); g != nil {
		t.Fatal("earlier attempts forgotten")
	}
}

func TestSessionsBounded(t *testing.T) {
	l := newLoginState("")
	l.sessions["soonest"] = time.Now().Add(time.Minute)
	for i := 0; i < maxSessions+5; i++ {
		l.startSession(httptest.NewRecorder(), nil)
	}
	if len(l.sessions) != maxSessions {
		t.Fatalf("%d sessions", len(l.sessions))
	}
	if _, ok := l.sessions["soonest"]; ok {
		t.Fatal("the session that ends first was kept")
	}
}

// The goroutine that clears idle connections ends with its listener (the web page can be switched off and on).
func TestConnReaperEnds(t *testing.T) {
	tr := newConnTracker(1, 1, 20*time.Millisecond)
	before := runtime.NumGoroutine()
	for i := 0; i < 20; i++ {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		l := tr.listen(ln)
		l.Close()
		l.Close() // twice: no panic
	}
	for i := 0; i < 100 && runtime.NumGoroutine() > before+2; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before+2 {
		t.Fatalf("%d goroutines, %d before", n, before)
	}
}
