package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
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
	for i := 0; i < maxFailures; i++ {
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

func TestWebServerLimits(t *testing.T) {
		t.Fatalf("Fristen: %+v", s)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	go func() {
		for {
			c, err := lim.Accept()
			if err != nil {
				return
			}
		}
	}()
	}
	}
	}
}
