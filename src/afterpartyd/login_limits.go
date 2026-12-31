package main

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// Grenzen der Anmeldung: ein Versuch zählt als Fehlversuch, bevor das Passwort geprüft wird (gleichzeitige Versuche
// bekommen so nicht alle eine Prüfung). Gesperrt wird nur je Adresse (IPv6 je /56); eine gesperrte Adresse verliert
// ihren Eintrag nie vor Ablauf, auch wenn jemand mit vielen Adressen die Liste füllt. Über alle Adressen gibt es keine
// Sperre, sonst könnte jeder im Netz den Besitzer aussperren, aber eine gemeinsame Bremse (guessBrake). Höchstens zwei
// PBKDF2-Prüfungen laufen gleichzeitig.
//
// Bewusste Abwägung (nicht wieder ändern ohne neue Gründe): Adressen, die in einer Liste voller Sperren keinen Platz
// finden, teilen sich den Eintrag overflowKey. Er wird gezählt und protokolliert, sperrt aber nie, sondern bremst nur:
// zusammen eine Prüfung je 10 s (strictBrake), höchstens 3 in der Warteschlange; wer darüber kommt, bekommt sofort 429
// mit Retry-After und versucht es gleich wieder. Ein richtiges Passwort kommt so durch, sobald die Flut nachlässt. Eine harte Sperre dort hätte jeder mit vielen Adressen gegen den Besitzer auslösen können; die
// Bremse begrenzt Rateversuche auf 6 je Minute. In einem üblichen Heimnetz (/24, rund
// 254 Adressen, weniger als maxFailEntries) läuft die Liste nicht voll. Die Firewall begrenzt die Absender nur mit FIREWALL_FROM.
const (
	maxFailEntries = 1024
	overflowKey    = "overflow" // gemeinsamer Eintrag, wenn die Liste voller Sperren ist; nie verdrängt, nie gesperrt
)

var (
	failDelay = time.Second
	verifySem = make(chan struct{}, 2)
	sleepFn   = time.Sleep
	nowFn     = time.Now
	// gemeinsame Bremse aller Prüfungen: 10 sofort, dann eine je Sekunde
	guessBrake = &brake{interval: time.Second, burst: 10}
	// Adressen, für die eine Liste voller Sperren keinen Platz hat (gemeinsamer Eintrag overflowKey): zusammen eine
	// Prüfung je 10 s (6 je Minute)
	strictBrake = &brake{interval: 10 * time.Second}
)

// brake: höchstens burst Prüfungen sofort, danach eine je interval; wer darüber liegt, wartet (nie abgewiesen).
type brake struct {
	mu       sync.Mutex
	interval time.Duration
	burst    int
	next     time.Time
}

// loginKey: Schlüssel der Sperre; IPv6 je /56 (ein Anschluss hat dort viele Adressen und oft mehrere /64)
func loginKey(ip string) string {
	a := net.ParseIP(ip)
	if a == nil || a.To4() != nil {
		return ip
	}
	return a.Mask(net.CIDRMask(56, 128)).String() + "/56"
}

// admit zählt den Versuch vorab; nil: diese Adresse ist gesperrt, wait in Sekunden. hash: das Passwort zum Zeitpunkt
// des Versuchs. strict: der gemeinsame Eintrag overflowKey (Liste voller Sperren): nur die strengere Bremse.
func (l *loginState) admit(ip string) (f *failure, hash string, wait int, strict bool) {
	key := loginKey(ip)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.fails[key] == nil && len(l.fails) >= maxFailEntries && !l.evictFailLocked(now) {
		key = overflowKey
	}
	if f = l.fails[key]; f != nil && now.Before(f.until) {
		return nil, "", int(f.until.Sub(now).Seconds()) + 1, false
	}
	if f == nil {
		f = &failure{}
		l.fails[key] = f
	}
	f.last = now
	if key == overflowKey { // nur zählen und bremsen, nie sperren (siehe oben)
		if f.n++; f.n == 1 || f.n%60 == 0 {
			logf("Login: address list full of locked addresses, %d attempts from further addresses (slowed to one per 10 s)", f.n)
		}
		return f, l.hash, 0, true
	}
	if f.n++; f.n >= maxFailures {
		f.n, f.until = 0, now.Add(lockDuration)
	}
	return f, l.hash, 0, false
}

// passedLocked: richtiges Passwort, der vorab gezählte Versuch zählt nicht (l.mu gehalten).
func (l *loginState) passedLocked(f *failure) {
	f.n, f.until = 0, time.Time{}
}

// evictFailLocked macht Platz: Einträge ohne Sperre, deren letzter Versuch eine Sperrdauer zurückliegt, sonst der
// älteste ohne Sperre. Gesperrte und overflowKey bleiben. false: kein Platz (dann gilt overflowKey).
func (l *loginState) evictFailLocked(now time.Time) bool {
	for ip, f := range l.fails {
		if ip != overflowKey && now.After(f.until) && now.Sub(f.last) > lockDuration {
			delete(l.fails, ip)
		}
	}
	if len(l.fails) < maxFailEntries {
		return true
	}
	oldest, ot := "", time.Time{}
	for ip, f := range l.fails {
		if ip != overflowKey && !now.Before(f.until) && (oldest == "" || f.last.Before(ot)) {
			oldest, ot = ip, f.last
		}
	}
	if oldest == "" {
		return false
	}
	delete(l.fails, oldest)
	return true
}

// wait: wie lange diese Prüfung warten muss; reserviert ihren Platz.
func (b *brake) wait(now time.Time) time.Duration {
	d, _ := b.reserve(now, 0)
	return d
}

// reserve: wie wait, aber mit ahead > 0 nur, wenn der nächste freie Platz weniger als ahead entfernt ist; sonst
// false und nichts reserviert (die Warteschlange bleibt so kurz, niemand wartet Stunden).
func (b *brake) reserve(now time.Time, ahead time.Duration) (time.Duration, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if floor := now.Add(-time.Duration(b.burst) * b.interval); b.next.Before(floor) {
		b.next = floor
	}
	t := b.next
	if ahead > 0 && t.Sub(now) >= ahead {
		return 0, false
	}
	b.next = b.next.Add(b.interval)
	if t.After(now) {
		return t.Sub(now), true
	}
	return 0, true
}

// strictAhead: die strengere Bremse reserviert höchstens 30 s im Voraus (3 Plätze); darüber 429 mit Retry-After.
const strictAhead = 30 * time.Second

// guessAhead: how long a check may wait for its turn in the common brake; beyond that 429, so that a flood from many
// addresses cannot pile up waiting requests. maxSessions: signed-in browsers; the one that ends first makes room.
const (
	guessAhead  = 20 * time.Second
	maxSessions = 64
)

// check: password right? busy: not checked, too many attempts are waiting; the attempt must not count (uncount).
func (l *loginState) check(pw, hash string) (ok, busy bool) {
	d, free := guessBrake.reserve(nowFn(), guessAhead)
	if !free {
		return false, true
	}
	if d > 0 {
		sleepFn(d)
	}
	verifySem <- struct{}{}
	defer func() { <-verifySem }()
	if l.verify != nil {
		return l.verify(pw, hash), false
	}
	return verifyPassword(pw, hash), false
}

// uncount takes back an attempt that admit counted but nobody checked: a flood by others must not lock the owner out.
func (l *loginState) uncount(f *failure) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if f.n > 0 {
		f.n--
	} else if nowFn().Before(f.until) { // it was the attempt that locked the address
		f.n, f.until = maxFailures-1, time.Time{}
	}
}

// trimSessionsLocked keeps at most maxSessions (l.mu held).
func (l *loginState) trimSessionsLocked() {
	for len(l.sessions) > maxSessions {
		first, at := "", time.Time{}
		for k, exp := range l.sessions {
			if first == "" || exp.Before(at) {
				first, at = k, exp
			}
		}
		delete(l.sessions, first)
	}
}

// newWebHTTPServer: Fristen für Kopfzeilen, das Lesen (auch große Uploads im WLAN) und ruhende Verbindungen. Keine
// Schreibfrist: der Ereignisstrom (/api/events) und Protokolle bleiben offen. Mit t: Verbindungen gezählt
// (conn_limits.go), vor der Anmeldung kürzer geduldet.
func newWebHTTPServer(h http.Handler, t *connTracker) *http.Server {
	s := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 10 * time.Minute,
		IdleTimeout: 2 * time.Minute}
	if t != nil {
		s.ConnState, s.ConnContext = t.connState, t.connContext
	}
	return s
}
