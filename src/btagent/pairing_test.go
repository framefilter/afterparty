package main

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"
)

type pairFake struct {
	devs []btDev
	cues []string
	disc []string
	t    time.Time
}

// pairSetup ersetzt BlueZ, Rückmeldung und Uhr durch Attrappen.
func pairSetup(t *testing.T) (*pairingWindow, *pairFake) {
	t.Setenv("AFTERPARTY_RUN", t.TempDir())
	f := &pairFake{t: time.Unix(1_800_000_000, 0)}
	ol, od, oc, on := listDevices, disconnectDev, cue, now
	listDevices = func() []btDev { return f.devs }
	disconnectDev = func(a string) { f.disc = append(f.disc, a) }
	cue = func(name string, repeat bool) {
		if repeat {
			name += "*"
		}
		f.cues = append(f.cues, name)
	}
	now = func() time.Time { return f.t }
	t.Cleanup(func() { listDevices, disconnectDev, cue, now = ol, od, oc, on })
	return &pairingWindow{}, f
}

// Wie die Hersteller-Software: Öffnen trennt das verbundene Handy (nicht den Bluetooth-Lautsprecher als Ausgabe),
// Rückmeldung wiederholt; ein zweiter Druck schließt; das Fenster ist 5 Minuten offen.
func TestPairingWindowLikeStock(t *testing.T) {
	if *window != 5*time.Minute {
		t.Fatalf("Fenster %s", *window)
	}
	p, f := pairSetup(t)
	f.devs = []btDev{{addr: "AA", paired: true, connected: true}, {addr: "SP", paired: true, connected: true, sink: true}}
	p.toggle(*window)
	if !p.isOpen() || !reflect.DeepEqual(f.disc, []string{"AA"}) || !reflect.DeepEqual(f.cues, []string{"bt_pairing*"}) {
		t.Fatalf("offen %v, getrennt %v, Rückmeldung %v", p.isOpen(), f.disc, f.cues)
	}
	p.toggle(*window)
	if p.isOpen() || !reflect.DeepEqual(f.cues, []string{"bt_pairing*", "bt_cancelled"}) {
		t.Fatalf("zweiter Druck: offen %v, %v", p.isOpen(), f.cues)
	}
	p.toggle(*window)
	f.t = f.t.Add(5*time.Minute + time.Second)
	p.check()
	if p.isOpen() || f.cues[len(f.cues)-1] != "bt_closed" {
		t.Fatalf("nach 5 Minuten: offen %v, %v", p.isOpen(), f.cues)
	}
}

// Ein Gerät verbindet sich (neu gekoppelt oder vorher nicht verbunden): Rückmeldung "verbunden", das Fenster
// schließt kurz danach ohne weiteren Ring-Befehl. Der beim Öffnen noch verbundene Lautsprecher zählt nicht.
func TestPairingWindowClosesOnConnect(t *testing.T) {
	p, f := pairSetup(t)
	f.devs = []btDev{{addr: "SP", paired: true, connected: true, sink: true}, {addr: "OLD", paired: true}}
	p.toggle(*window)
	p.check()
	if len(f.cues) != 1 {
		t.Fatalf("ohne neues Gerät: %v", f.cues)
	}
	f.devs = append(f.devs, btDev{addr: "NEW", paired: true, connected: true})
	p.check()
	if !reflect.DeepEqual(f.cues, []string{"bt_pairing*", "bt_connected"}) || !p.isOpen() {
		t.Fatalf("verbunden: %v, offen %v", f.cues, p.isOpen())
	}
	f.t = f.t.Add(6 * time.Second)
	p.check()
	if p.isOpen() || len(f.cues) != 2 {
		t.Fatalf("danach: offen %v, %v", p.isOpen(), f.cues)
	}
}

// pairing=always: kein Fenster, der Knopf tut nichts.
func TestPairingAlways(t *testing.T) {
	p, f := pairSetup(t)
	p.always = true
	p.toggle(*window)
	if len(f.cues) != 0 || len(f.disc) != 0 {
		t.Fatalf("%v %v", f.cues, f.disc)
	}
}

// Beim Beenden (Bluetooth aus) schließt das Fenster und der Ring hört auf.
func TestPairingStopClosesTheWindow(t *testing.T) {
	p, f := pairSetup(t)
	p.toggle(*window)
	p.stop()
	if p.isOpen() || f.cues[len(f.cues)-1] != "bt_closed" {
		t.Fatalf("offen %v, %v", p.isOpen(), f.cues)
	}
}

// Der Zustand nennt die Länge des Fensters, auch wenn es zu ist: die Weboberfläche zeigt sie auf dem Knopf.
func TestPairingStateNamesTheWindow(t *testing.T) {
	p, _ := pairSetup(t)
	p.window = 5 * time.Minute
	p.writeState()
	b, err := os.ReadFile(os.Getenv("AFTERPARTY_RUN") + "/afterparty-bt-state.json")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Open   bool  `json:"open"`
		Window int64 `json:"window"`
	}
	if err := json.Unmarshal(b, &s); err != nil || s.Open || s.Window != 300 {
		t.Fatalf("Zustand %s (%v)", b, err)
	}
}

// Nur der zweite Druck meldet "abgebrochen" (eigener Ton); Ablauf und Programmende schließen still (bt_closed).
func TestPairingCancelIsNotATimeout(t *testing.T) {
	p, f := pairSetup(t)
	p.toggle(*window)
	p.toggle(*window)
	p.toggle(*window)
	f.t = f.t.Add(5*time.Minute + time.Second)
	p.check()
	p.toggle(*window)
	p.stop()
	want := []string{"bt_pairing*", "bt_cancelled", "bt_pairing*", "bt_closed", "bt_pairing*", "bt_closed"}
	if !reflect.DeepEqual(f.cues, want) {
		t.Fatalf("%v", f.cues)
	}
}
