package main

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"slices"
	"sync/atomic"
	"time"
)

// "afterpartyd -ble-setup": Einrichtung über Bluetooth (Improv), wie beim Home Assistant Voice PE. Läuft nur, solange
// der Lautsprecher sein Einrichtungsnetz offen hat, also noch kein WLAN kennt: Ein eingerichteter nimmt so nie ein
// fremdes WLAN an, auch nicht, wenn der Router gerade aus ist. Das Passwort geht wie beim Voice PE unverschlüsselt
// durch die Luft, einmal und aus der Nähe; dasselbe gilt für das Einrichtungsnetz des Herstellers, das daneben bleibt.
// Ein Tastendruck am Gerät gibt es frei (improv_auth.go). Der Dienst (services/blesetup.sh) wartet auf das Einrichtungsnetz und startet dann dieses Programm.

type improvRadio interface {
	advertise(state byte) error                         // ankündigen, auch wieder nach einer Verbindung
	accept(d time.Duration) (io.ReadWriteCloser, error) // nil, nil: keine Verbindung in dieser Zeit
	stop()                                              // Funk wie vorher
}

type improv struct {
	name   string
	radio  improvRadio
	setup  func() bool // Einrichtungsnetz offen?
	join   func(ssid, pass string) error
	joined func() bool // über uns im WLAN
	tick   time.Duration
	pause  time.Duration // vor dem nächsten Ankündigen
	gone   time.Duration // so lange ohne Einrichtungsnetz: anders eingerichtet, Schluss
	linger time.Duration // nach dem Beitritt: Zeit für die Antwort
	quiet  time.Duration // danach still, bis Home Assistant mit der Einrichtung fertig ist
	show   time.Duration // dann so lange als "eingerichtet" ankündigen
	idle   time.Duration // Verbindung ohne Anfrage
	logf   func(string, ...any)

	auth    *improvAuth
	waiting atomic.Bool // jemand ist verbunden, und es fehlt der Tastendruck

	joining   atomic.Int32
	lastSetup time.Time
	joinedAt  time.Time
}

// run kehrt zurück, wenn es nichts mehr einzurichten gibt.
func (m *improv) run() error {
	defer m.radio.stop()
	if !m.setup() {
		return nil
	}
	m.lastSetup = time.Now()
	last := ""
	for !m.over() {
		if err := m.radio.advertise(improvAwaiting); err != nil {
			if err.Error() != last {
				last = err.Error()
				m.logf("Setup over Bluetooth: cannot advertise: %v", err)
			}
			time.Sleep(m.pause)
			continue
		}
		if last != "ready" {
			last = "ready"
			m.logf("Setup over Bluetooth: ready, shown as %q", m.name)
		}
		for !m.over() {
			c, err := m.radio.accept(m.tick)
			if err != nil {
				return err
			}
			if c != nil {
				m.serve(c)
				break
			}
		}
		if !m.over() {
			time.Sleep(m.pause)
		}
	}
	if m.joined() {
		m.showDone()
	}
	return nil
}

// showDone: am Ende einmal "eingerichtet" ankündigen. Home Assistant übergeht ein Gerät, dessen Ankündigung gleich
// geblieben ist; nur so erscheint die Karte wieder, wenn der Lautsprecher später gelöscht wird. Erst, wenn dort der
// Ablauf dieser Einrichtung zu Ende ist (er wartet bis zu 10 s auf "Hinzufügen"), sonst zählt es nicht.
func (m *improv) showDone() {
	time.Sleep(m.quiet)
	if err := m.radio.advertise(improvProvisioned); err != nil {
		m.logf("Setup over Bluetooth: cannot show that it is set up: %v", err)
		return
	}
	time.Sleep(m.show)
}

// over: fertig? Während eines Beitritts verschwindet das Einrichtungsnetz, das zählt nicht.
func (m *improv) over() bool {
	now := time.Now()
	if m.joined() {
		if m.joinedAt.IsZero() {
			m.joinedAt = now
			m.logf("Setup over Bluetooth: the speaker is on the Wi-Fi")
		}
		return now.Sub(m.joinedAt) >= m.linger
	}
	if m.joining.Load() > 0 || m.setup() {
		m.lastSetup = now
	}
	return now.Sub(m.lastSetup) >= m.gone
}

// serve beantwortet eine Verbindung, bis sie endet, nichts mehr kommt oder die Einrichtung vorbei ist.
func (m *improv) serve(c io.ReadWriteCloser) {
	g := newGATT(m.name, func(b []byte) error { _, err := c.Write(b); return err }, m.countedJoin, m.auth, m.logf)
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	done := make(chan struct{})
	go func() {
		defer close(done)
		b := make([]byte, 700)
		for {
			n, err := c.Read(b)
			if err != nil || n == 0 {
				return
			}
			last.Store(time.Now().UnixNano())
			if r := g.handle(b[:n]); r != nil {
				if _, err := c.Write(r); err != nil {
					return
				}
			}
		}
	}()
	defer m.waiting.Store(false)
	for open := true; open && !m.over(); {
		m.waiting.Store(g.refresh())
		select {
		case <-done:
			open = false
		case <-time.After(m.tick):
			open = m.joining.Load() > 0 || time.Since(time.Unix(0, last.Load())) < m.idle
		}
	}
	g.close()
	c.Close()
	<-done
}

func (m *improv) countedJoin(ssid, pass string) error {
	m.joining.Add(1)
	defer m.joining.Add(-1)
	if m.join == nil {
		return errors.New("no way to join a Wi-Fi")
	}
	return m.join(ssid, pass)
}

// setupAddr: Adresse des Lautsprechers in seinem eigenen Einrichtungsnetz ("" ohne eines). Nur sie zählt, nicht das
// ganze Netz: Handy-Hotspots benutzen denselben Bereich.
func setupAddr() string {
	if hw.Erase == nil {
		return ""
	}
	p, err := netip.ParsePrefix(hw.Erase.SetupNet)
	if err != nil {
		return ""
	}
	return p.Masked().Addr().Next().String()
}

func withoutSetupAddr(ips []string) []string {
	own := setupAddr()
	return slices.DeleteFunc(ips, func(ip string) bool { return ip == own })
}

var errNotSetupNet = errors.New("not the speaker's own setup network")

// improvCommand: das Programm hinter "-ble-setup".
func improvCommand() int {
	joined, err := runImprov(logf)
	return improvExit(joined, err, logf)
}

// improvExit: 0 nichts mehr einzurichten, 3 über uns beigetreten (der Dienst bietet es nicht wieder an, solange das
// Einrichtungsnetz noch steht), 4 fremdes Netz mit demselben Adressbereich, 1 Fehler.
func improvExit(joined bool, err error, logf func(string, ...any)) int {
	switch {
	case errors.Is(err, errNotSetupNet):
		return 4
	case err != nil:
		logf("Setup over Bluetooth: %v", err)
		return 1
	case joined:
		return 3
	}
	return 0
}

func runImprov(logf func(string, ...any)) (joined bool, err error) {
	own := setupAddr()
	setup := func() bool { return own != "" && slices.Contains(allIPv4(), own) }
	if !setup() {
		return false, errNotSetupNet
	}
	mac := deviceMAC()
	name := "Afterparty " + announceHost(mac)[len("afterparty-"):]
	r, err := openImprovRadio(mac, name)
	if err != nil {
		return false, err
	}
	j := newImprovJoiner("https://"+own+"/goform/HandleSACConfiguration", func() bool { return len(announceIPs()) > 0 }, logf)
	auth := &improvAuth{}
	m := &improv{name: name, auth: auth, radio: r, setup: setup, join: j.join, joined: j.joined, tick: 500 * time.Millisecond,
		pause: 3 * time.Second, gone: 30 * time.Second, linger: 5 * time.Second, quiet: 15 * time.Second, show: 15 * time.Second, idle: 5 * time.Minute, logf: logf}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go auth.listenButtons(ctx, busSock, 2*time.Second)
	go showSetup(ctx, busSock, m.waiting.Load)
	err = m.run()
	return j.joined(), err
}
