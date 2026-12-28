package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHeartbeatFresh(t *testing.T) {
	d := t.TempDir()
	alive, up := filepath.Join(d, "alive"), filepath.Join(d, "uptime")
	os.WriteFile(up, []byte("1000.42 1800.10\n"), 0o644)
	for _, c := range []struct {
		hb   string
		want bool
	}{{"1000\n", true}, {"710", true}, {"699", false}, {"1200", false}, {"", false}, {"x", false}} {
		os.WriteFile(alive, []byte(c.hb), 0o644)
		if got := heartbeatFresh(alive, up); got != c.want {
			t.Errorf("Lebenszeichen %q: %v", c.hb, got)
		}
	}
	os.Remove(alive)
	if heartbeatFresh(alive, up) {
		t.Error("ohne Datei frisch")
	}
}

// Hängt der Hook, während ein Wecker oder Timer klingelt oder jemand mit dem Sprachassistenten spricht, wartet der
// Neustart (weiter füttern), höchstens wdMaxDefer Sekunden ab dem Hängen; danach startet das Gerät trotzdem neu.
func TestWatchdogDefersWhileBusy(t *testing.T) {
	d := t.TempDir()
	alive, busy, up := filepath.Join(d, "alive"), filepath.Join(d, "busy"), filepath.Join(d, "uptime")
	at := func(s string) { os.WriteFile(up, []byte(s+".00 1.00\n"), 0o644) }
	os.WriteFile(alive, []byte("1000\n"), 0o644)
	w := &wdState{alive: alive, busy: busy, uptime: up}
	at("1100")
	if feed, _ := w.decide(); !feed {
		t.Fatal("Hook lebt: nicht gefüttert")
	}
	at("1350") // Lebenszeichen 350 s alt, nichts klingelt
	if feed, _ := w.decide(); feed {
		t.Fatal("Hook hängt ohne Grund: weiter gefüttert")
	}
	os.WriteFile(busy, []byte("1345\n"), 0o644) // afterpartyd meldet: Wecker klingelt
	if feed, why := w.decide(); !feed || why == "" {
		t.Fatalf("während des Weckers neu gestartet (%v %q)", feed, why)
	}
	at(fmt.Sprint(1350 + wdMaxDefer + 10)) // obere Grenze überschritten, Meldung noch frisch
	os.WriteFile(busy, []byte(fmt.Sprint(1350+wdMaxDefer+5)), 0o644)
	if feed, _ := w.decide(); feed {
		t.Fatal("über die Grenze hinaus aufgeschoben")
	}
	// alte Meldung (afterpartyd hängt selbst): kein Aufschub
	w = &wdState{alive: alive, busy: busy, uptime: up}
	at("1350")
	os.WriteFile(busy, []byte("1200\n"), 0o644)
	if feed, _ := w.decide(); feed {
		t.Fatal("veraltete Meldung schiebt den Neustart auf")
	}
	// Hook lebt wieder: Zähler zurück
	os.WriteFile(alive, []byte("1350\n"), 0o644)
	if feed, _ := w.decide(); !feed || w.staleSince != 0 {
		t.Fatal("nach dem Hängen nicht zurückgesetzt")
	}
}

// busyReason: Wecker (auch im Schlummern), klingelnder Timer, Sprachassistent nicht im Ruhezustand.
func TestWatchdogBusyReason(t *testing.T) {
	ta := newTestApp(t, "2026-03-10 07:00:00")
	if r := ta.app.watchdogBusy(); r != "" {
		t.Fatalf("ruhig, aber %q", r)
	}
	ta.app.pl.PlayTone("timer", "Tee", toneTimer, true)
	if r := ta.app.watchdogBusy(); r != "timer" {
		t.Fatalf("Timer klingelt, aber %q", r)
	}
	ta.app.pl.Stop()
	ta.app.pl.PlayTone("radio", "x", toneTimer, false)
	if r := ta.app.watchdogBusy(); r != "" {
		t.Fatalf("Radio zählt nicht: %q", r)
	}
}

// Startet der Watchdog das Gerät gleich neu (Hook hängt, kein Aufschub), schreibt er den Merker quiet-boot: der
// nächste Start bleibt leise (hook.sh quiet_boot). Lebt der Hook wieder, ist der Merker weg.
func TestWatchdogQuietBootMarker(t *testing.T) {
	d := t.TempDir()
	old := dataDir
	dataDir = d
	t.Cleanup(func() { dataDir = old })
	alive, up := filepath.Join(d, "alive"), filepath.Join(d, "uptime")
	marker := filepath.Join(d, "quiet-boot")
	os.WriteFile(alive, []byte("1000\n"), 0o644)
	os.WriteFile(up, []byte("1100.00 1\n"), 0o644)
	w := &wdState{alive: alive, busy: filepath.Join(d, "busy"), uptime: up}
	if feed, msg := w.step(); !feed || msg != "" {
		t.Fatalf("lebt: %v %q", feed, msg)
	}
	os.WriteFile(up, []byte("1400.00 1\n"), 0o644)
	feed, msg := w.step()
	if _, err := os.Stat(marker); feed || err != nil || !strings.Contains(msg, "restarts") {
		t.Fatalf("hängt: feed %v, Merker %v, %q", feed, err, msg)
	}
	if _, msg := w.step(); msg != "" {
		t.Fatalf("Meldung wiederholt: %q", msg)
	}
	os.WriteFile(alive, []byte("1400\n"), 0o644)
	feed, msg = w.step()
	if _, err := os.Stat(marker); !feed || err == nil || msg != "Watchdog: hook alive again" {
		t.Fatalf("wieder da: feed %v, Merker noch da %v, %q", feed, err == nil, msg)
	}
}
