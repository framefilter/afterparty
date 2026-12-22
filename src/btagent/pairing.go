package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

// Pairing-Fenster wie in der Hersteller-Software (audio-ui): Der Lautsprecher ist normalerweise weder sichtbar
// noch koppelbar (schon gekoppelte, vertraute Geräte verbinden sich trotzdem von selbst wieder). Ein kurzer Druck
// auf den Bluetooth-Knopf trennt das verbundene Handy und öffnet das Fenster für -pairing-window (5 Minuten);
// ein zweiter Druck schließt es früher. Verbindet sich ein Gerät, schließt es sich kurz darauf von selbst.
//
// Der Knopf meldet sich über den WAMP-Router des Invoke (mcu-interface -> com.harman.test.inputEvent
// ["bluetooth", "0"]; den langen Druck wertet die Hersteller-Software nur für Fehlerberichte aus, FORK_NOTES.md).
// Rückmeldung über afterpartyd (POST /ring): Muster und Töne der Hersteller-Software, soweit das Zielgerät sie hat.

const (
	cuePairing   = "bt_pairing"   // Fenster offen (wiederholt, bis eine andere Rückmeldung kommt)
	cueConnected = "bt_connected" // Gerät verbunden
	cueClosed    = "bt_closed"    // Fenster ohne Verbindung geschlossen (Ablauf, Programmende): Ring aus
	cueCancelled = "bt_cancelled" // Fenster durch den zweiten Druck geschlossen: Ring aus, eigener Ton
)

// btDev: ein Gerät aus BlueZ (sink = Bluetooth-Lautsprecher als Ausgabe, sink.go)
type btDev struct {
	addr                    string
	paired, connected, sink bool
}

// austauschbar für Tests
var (
	listDevices   = bluezDevices
	disconnectDev = func(addr string) { go disconnectNow(addr) }
	cue           = postCue
	now           = time.Now
)

type pairingWindow struct {
	mu      sync.Mutex
	always  bool
	open    bool
	until   time.Time
	window  time.Duration   // Länge des Fensters (-pairing-window), steht im Zustand für die Weboberfläche
	known   map[string]bool // beim Öffnen gekoppelte oder verbundene Geräte
	settled time.Time       // Zeitpunkt einer Verbindung (Fenster schließt kurz danach)
}

var pw = &pairingWindow{}

func (p *pairingWindow) isOpen() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.always || p.open
}

// bluezDevices liefert alle Geräte aus BlueZ.
func bluezDevices() []btDev {
	objs := managedObjects()
	sinks := map[string]bool{}
	for _, d := range sinkDevices(objs) {
		sinks[d.Addr] = true
	}
	var out []btDev
	for _, ifs := range objs {
		d, ok := ifs["org.bluez.Device1"]
		if !ok {
			continue
		}
		a, _ := d["Address"].Value().(string)
		if a == "" {
			continue
		}
		dev := btDev{addr: strings.ToUpper(a), sink: sinks[strings.ToUpper(a)]}
		dev.paired, _ = d["Paired"].Value().(bool)
		dev.connected, _ = d["Connected"].Value().(bool)
		out = append(out, dev)
	}
	return out
}

func disconnectNow(addr string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := devCall(ctx, addr, "Disconnect"); err != nil {
		log.Printf("Disconnect %s: %v", addr, err)
	}
}

// writeState schreibt den Zustand nach $AFTERPARTY_RUN/afterparty-bt-state.json (liest afterpartyd für Weboberfläche und Home Assistant).
func (p *pairingWindow) writeState() {
	p.mu.Lock()
	open := p.always || p.open
	until := p.until.Unix()
	if !p.open {
		until = 0
	}
	win := int64(p.window.Seconds())
	p.mu.Unlock()
	b, _ := json.Marshal(map[string]any{"open": open, "until": until, "window": win})
	run := os.Getenv("AFTERPARTY_RUN")
	if run == "" {
		run = "/run"
	}
	tmp := run + "/afterparty-bt-state.json.new"
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, run+"/afterparty-bt-state.json")
	}
}

// Set öffnet oder schließt das Fenster auf Befehl ("open" | "close" | "toggle").
func (p *pairingWindow) Set(action string, window time.Duration) {
	p.mu.Lock()
	open := p.open
	p.mu.Unlock()
	switch action {
	case "open":
		if !open {
			p.toggle(window)
		}
	case "close":
		if open {
			p.toggle(window)
		}
	default:
		p.toggle(window)
	}
}

// toggle wird vom Knopf aufgerufen.
func (p *pairingWindow) toggle(window time.Duration) {
	p.mu.Lock()
	if p.always {
		p.mu.Unlock()
		return
	}
	if p.open {
		p.mu.Unlock()
		p.close("Pairing window closed", cueCancelled)
		return
	}
	p.mu.Unlock()
	known := map[string]bool{}
	for _, d := range listDevices() {
		if d.connected && !d.sink {
			log.Printf("Disconnecting %s for pairing", d.addr)
			disconnectDev(d.addr)
		}
		known[d.addr] = d.paired || d.connected
	}
	p.mu.Lock()
	p.open, p.until, p.known, p.settled, p.window = true, now().Add(window), known, time.Time{}, window
	p.mu.Unlock()
	log.Printf("Pairing window open for %s", window)
	cue(cuePairing, true)
	p.writeState()
}

// close schließt das Fenster (c: Rückmeldung, "" = keine).
func (p *pairingWindow) close(msg, c string) {
	p.mu.Lock()
	p.open = false
	p.mu.Unlock()
	log.Print(msg)
	if c != "" {
		cue(c, false)
	}
	p.writeState()
}

// stop: Programmende (Bluetooth aus): ein offenes Fenster schließen, damit der Ring aufhört.
func (p *pairingWindow) stop() {
	if p.isOpen() && !p.always {
		p.close("Pairing window closed: stopping", cueClosed)
	}
}

// check läuft im tick(): schließt das Fenster nach Ablauf oder kurz nach einer Verbindung. Als Verbindung zählt ein
// neu gekoppeltes Gerät oder eines, das beim Öffnen weder gekoppelt noch verbunden war und jetzt verbunden ist
// (der Bluetooth-Lautsprecher als Ausgabe zählt nicht).
func (p *pairingWindow) check() {
	p.mu.Lock()
	open, until, known, settled := p.open, p.until, p.known, p.settled
	p.mu.Unlock()
	switch {
	case !open:
	case now().After(until):
		p.close("Pairing window expired", cueClosed)
	case !settled.IsZero():
		if now().Sub(settled) > 5*time.Second {
			p.close("Pairing window closed after connecting", "") // "verbunden" hat die Wiederholung abgelöst
		}
	default:
		for _, d := range listDevices() {
			if !d.sink && !known[d.addr] && (d.paired || d.connected) {
				p.mu.Lock()
				p.settled = now()
				p.mu.Unlock()
				log.Printf("Device connected (%s): window closes in 5 s", d.addr)
				cue(cueConnected, false)
				return
			}
		}
	}
}

// postCue: Rückmeldung über afterpartyd (übersetzt sie fürs Zielgerät; ohne Ring und Töne ohne Wirkung).
func postCue(name string, repeat bool) {
	if !lf.Connected() {
		return
	}
	go func() {
		if err := lf.Post("/ring", map[string]any{"animation": name, "repeat": repeat}, nil); err != nil {
			log.Printf("Ring %s: %v", name, err)
		}
	}()
}
