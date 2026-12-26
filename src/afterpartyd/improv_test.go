package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Home Assistant ordnet das Bluetooth-Gerät dem Lautsprecher im Netz über die Adresse zu: WLAN + 2 im letzten Byte.
func TestImprovAddressMatchesHomeAssistant(t *testing.T) {
	for mac, want := range map[string][6]byte{
		"02:00:00:00:00:a1": {0xa3, 0, 0, 0, 0, 0x02}, // niederwertiges Byte zuerst, wie im HCI-Befehl
		"02:00:00:00:00:ff": {0x01, 0, 0, 0, 0, 0x02}, // ohne Übertrag
	} {
		if got, ok := improvAddress(mac); !ok || got != want {
			t.Errorf("%s: % x, %v", mac, got, ok)
		}
	}
	if _, ok := improvAddress("kaputt"); ok {
		t.Error("kaputte Adresse angenommen")
	}
	// Ersatz, falls der Chip sie ablehnt: gültige zufällige Adresse (die zwei obersten Bits gesetzt)
	if a := improvFallbackAddress([6]byte{0xa3, 0, 0, 0, 0, 0x02}); a[5]&0xc0 != 0xc0 || a == [6]byte{0xa3, 0, 0, 0, 0, 0x02} {
		t.Errorf("Ersatz % x", a)
	}
}

func TestImprovAdvertisingFits(t *testing.T) {
	if d := improvAdvData(improvAuthorized); len(d) != 32 || d[0] != 31 {
		t.Fatalf("% x", d)
	}
	if d := improvScanRsp(strings.Repeat("ä", 40)); len(d) != 32 || d[0] != 30 { // nicht mitten in einem Zeichen gekürzt
		t.Fatalf("% x", d)
	}
	if d := improvScanRsp("Afterparty 000001"); d[0] != 19 || string(d[3:20]) != "Afterparty 000001" {
		t.Fatalf("% x", d)
	}
}

// Die eigene Adresse des Einrichtungsnetzes ist kein WLAN; ein Handy-Hotspot im selben Bereich schon.
func TestSetupNetworkIsNoWifi(t *testing.T) {
	old := hw
	hw = targets["invoke"]
	defer func() { hw = old }()
	got := withoutSetupAddr([]string{"192.168.43.1", "192.168.43.77", "192.0.2.5"})
	if strings.Join(got, " ") != "192.168.43.77 192.0.2.5" {
		t.Fatalf("%v", got)
	}
}

func TestImprovJoin(t *testing.T) {
	for _, works := range []bool{true, false} {
		var n atomic.Int32
		var up atomic.Bool
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.ParseForm()
			if r.Form.Get("SSID") != "a & b=c" || r.Form.Get("Passphrase") != "p+ä %1234" || r.Form.Get("Security") != "WPA-PSK" {
				t.Errorf("Formular %v", r.Form)
			}
			if n.Add(1) == 1 {
				w.Write([]byte("reconnect")) // der Zugangspunkt wechselt erst den Kanal
				return
			}
			w.Write([]byte("continue"))
			up.Store(works)
		}))
		said := ""
		j := &improvJoiner{url: srv.URL, up: up.Load, wait: 300 * time.Millisecond, poll: 5 * time.Millisecond,
			logf: func(f string, a ...any) { said += fmt.Sprintf(f, a...) }}
		err := j.join("a & b=c", "p+ä %1234")
		srv.Close()
		if (err == nil) != works || n.Load() != 2 || j.joined() != works {
			t.Fatalf("works %v: %v nach %d Anfragen, joined %v", works, err, n.Load(), j.joined())
		}
		if err != nil {
			said += err.Error()
		}
		if strings.Contains(said, "a & b") || strings.Contains(said, "p+") {
			t.Fatal("Zugangsdaten im Protokoll")
		}
	}
	j := &improvJoiner{up: func() bool { return true }}
	if j.join("x", "12345678") == nil {
		t.Fatal("neues WLAN trotz bestehender Verbindung")
	}
	// Zu kurz für WPA: sofort ablehnen, statt eine Minute zu warten
	j = &improvJoiner{up: func() bool { return false }, wait: time.Hour}
	for _, p := range []string{"", "1234567", strings.Repeat("x", 65)} {
		if j.join("x", p) == nil {
			t.Fatalf("Passwort mit %d Zeichen angenommen", len(p))
		}
	}
}

// Während des Beitritts reißt die Verbindung oft ab: derselbe Befehl noch einmal, währenddessen oder danach, gelingt.
func TestImprovJoinRepeated(t *testing.T) {
	var n atomic.Int32
	var up atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Write([]byte("continue"))
		time.AfterFunc(30*time.Millisecond, func() { up.Store(true) })
	}))
	defer srv.Close()
	j := &improvJoiner{url: srv.URL, up: up.Load, wait: time.Second, poll: 5 * time.Millisecond, logf: func(string, ...any) {}}
	c := make(chan error, 2)
	for range 2 {
		go func() { c <- j.join("a", "12345678") }()
	}
	if e1, e2, e3 := <-c, <-c, j.join("a", "12345678"); e1 != nil || e2 != nil || e3 != nil || n.Load() != 1 {
		t.Fatalf("%v, %v, %v nach %d Anfragen", e1, e2, e3, n.Load())
	}
}

// fakeRadio: Funk ohne Bluetooth; jede Verbindung ist ein Kanalpaar.
type fakeRadio struct {
	mu       sync.Mutex
	on       int // wie oft angekündigt
	off      int
	failOn   int // so viele Ankündigungen scheitern
	conns    chan io.ReadWriteCloser
	accepted int
	states   []byte // als was angekündigt
}

func (r *fakeRadio) advertise(state byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.states = append(r.states, state)
	if r.on++; r.on <= r.failOn {
		return errors.New("status 0x0c")
	}
	return nil
}
func (r *fakeRadio) stop() { r.mu.Lock(); r.off++; r.mu.Unlock() }
func (r *fakeRadio) accept(d time.Duration) (io.ReadWriteCloser, error) {
	select {
	case c := <-r.conns:
		r.mu.Lock()
		r.accepted++
		r.mu.Unlock()
		return c, nil
	case <-time.After(d):
		return nil, nil
	}
}
func (r *fakeRadio) count() (on, off, accepted int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.on, r.off, r.accepted
}

// packetConn: hält Pakete zusammen wie der ATT-Kanal.
type packetConn struct {
	in, out chan []byte
	once    sync.Once
	closed  chan struct{}
}

func newPacketConn() *packetConn {
	return &packetConn{in: make(chan []byte, 9), out: make(chan []byte, 99), closed: make(chan struct{})}
}
func (c *packetConn) Read(b []byte) (int, error) {
	select {
	case p, ok := <-c.in:
		if !ok {
			return 0, io.EOF
		}
		return copy(b, p), nil
	case <-c.closed:
		return 0, io.EOF
	}
}
func (c *packetConn) Write(b []byte) (int, error) {
	c.out <- append([]byte{}, b...)
	return len(b), nil
}
func (c *packetConn) Close() error { c.once.Do(func() { close(c.closed) }); return nil }

func improvRun(t *testing.T, r *fakeRadio, setup *atomic.Bool, joined func() bool, join func(string, string) error) (done chan error) {
	t.Helper()
	auth := &improvAuth{}
	auth.press()
	im := &improv{name: "Afterparty 000001", radio: r, auth: auth, setup: setup.Load, online: joined, join: join, joined: joined, tick: 5 * time.Millisecond,
		pause: time.Millisecond, gone: 100 * time.Millisecond, linger: 30 * time.Millisecond, quiet: 60 * time.Millisecond, show: 30 * time.Millisecond, idle: time.Second, logf: t.Logf}
	done = make(chan error, 1)
	go func() { done <- im.run() }()
	return done
}

func improvEnd(t *testing.T, done chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("hört nicht auf")
	}
}

// Ohne Einrichtungsnetz kündigt sich nichts an: Ein eingerichteter Lautsprecher nimmt nie ein neues WLAN an, auch nicht,
// wenn der Router gerade aus ist.
func TestImprovOnlyInSetupMode(t *testing.T) {
	var setup atomic.Bool
	r := &fakeRadio{conns: make(chan io.ReadWriteCloser)}
	improvEnd(t, improvRun(t, r, &setup, func() bool { return false }, nil))
	if on, _, _ := r.count(); on != 0 {
		t.Fatal("angekündigt, obwohl nicht im Einrichtungsmodus")
	}
}

// Nach dem Beitritt bleibt die Verbindung kurz bestehen (die Antwort muss ankommen), dann ist Schluss, und der Funk ist
// wieder wie vorher. Dass das Einrichtungsnetz während des Beitritts verschwindet, beendet nichts.
func TestImprovJoinsThenStops(t *testing.T) {
	var setup, joined atomic.Bool
	setup.Store(true)
	r := &fakeRadio{conns: make(chan io.ReadWriteCloser, 1)}
	done := improvRun(t, r, &setup, joined.Load, func(string, string) error {
		setup.Store(false)
		time.Sleep(150 * time.Millisecond) // länger als "gone"
		joined.Store(true)
		return nil
	})
	c := newPacketConn()
	r.conns <- c
	h := newGATT("", nil, nil, &improvAuth{}, t.Logf).hs
	c.in <- append(append([]byte{0x12}, le16(h["result"]+1)...), 1, 0)
	c.in <- pdu(0x12, []uint16{h["cmd"]}, wifiCommand("n", "12345678")...)
	for ok := false; !ok; {
		select {
		case p := <-c.out:
			ok = p[0] == 0x1b && le(p[1:]) == h["result"]
		case <-time.After(2 * time.Second):
			t.Fatal("keine Antwort nach dem Beitritt")
		}
	}
	improvEnd(t, done)
	if _, off, _ := r.count(); off == 0 {
		t.Fatal("Funk nicht zurückgestellt")
	}
	// Zum Schluss einmal "eingerichtet": nur ein anderer Zustand bringt nach "Alle Einstellungen löschen" die Karte in
	// Home Assistant zurück. Vorher immer derselbe Zustand, sonst merkt es sich das Gerät mitten in der Einrichtung.
	if n := len(r.states); n < 2 || r.states[n-1] != improvProvisioned || strings.Trim(string(r.states[:n-1]), "\x01") != "" {
		t.Fatalf("angekündigt als % x", r.states)
	}
}

// Das Einrichtungsnetz steht nach dem Beitritt noch kurz: Der Dienst startet das Programm dann wieder, und es darf sich
// nicht noch einmal als uneingerichtet ankündigen.
func TestImprovNotAgainOnWifi(t *testing.T) {
	var setup atomic.Bool
	setup.Store(true)
	r := &fakeRadio{conns: make(chan io.ReadWriteCloser)}
	improvEnd(t, improvRun(t, r, &setup, func() bool { return true }, nil))
	if on, off, _ := r.count(); on != 0 || off == 0 {
		t.Fatalf("auf dem WLAN, trotzdem angekündigt als % x", r.states)
	}
}

// Kurze Abbrüche sind normal: weiter ankündigen, so oft es sein muss. Auch ein Fehler beim Ankündigen ist nicht das Ende.
func TestImprovKeepsOffering(t *testing.T) {
	var setup atomic.Bool
	setup.Store(true)
	r := &fakeRadio{conns: make(chan io.ReadWriteCloser, 9), failOn: 2}
	done := improvRun(t, r, &setup, func() bool { return false }, nil)
	for range 5 {
		c := newPacketConn()
		close(c.in)
		r.conns <- c
	}
	if !waitFor(func() bool { on, _, n := r.count(); return n == 5 && on >= 8 }) {
		on, _, n := r.count()
		t.Fatalf("%d Verbindungen, %d Ankündigungen", n, on)
	}
	setup.Store(false) // über das Einrichtungsnetz eingerichtet
	improvEnd(t, done)
}

func TestHCIAnswer(t *testing.T) {
	if r, st, ok := hciAnswer([]byte{4, 0x0e, 6, 1, 0x6c, 0x0c, 0, 1, 0}, hciReadLEHost); !ok || st != 0 || len(r) != 2 || r[0] != 1 {
		t.Fatalf("% x %d %v", r, st, ok)
	}
	if _, st, ok := hciAnswer([]byte{4, 0x0f, 4, 0x12, 1, 0x05, 0x20}, hciRandomAddress); !ok || st != 0x12 {
		t.Fatal(st, ok)
	}
	for _, b := range [][]byte{nil, {4, 0x0e}, {4, 0x0e, 4, 1, 0x08, 0x20, 0}, {4, 0x0f, 4, 0, 1, 0x05, 0x20}} { // fremd oder nur "läuft"
		if _, _, ok := hciAnswer(b, hciRandomAddress); ok {
			t.Fatalf("% x", b)
		}
	}
}
