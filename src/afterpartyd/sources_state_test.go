package main

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// restartSources: neues afterpartyd mit demselben /run.
func restartSources(t *testing.T) *testApp {
	r := newTestApp(t, "2026-10-01 20:00:00")
	r.src.restore()
	return r
}

func TestSourcesSurviveRestart(t *testing.T) {
	old := runDir
	runDir = t.TempDir()
	t.Cleanup(func() { runDir = old })
	os.WriteFile(filepath.Join(runDir, "afterparty-svc-librespot.pid"), []byte(strconv.Itoa(os.Getpid())), 0o600)
	ta := newTestApp(t, "2026-10-01 20:00:00")
	ta.src.Update("tidal", "playing", nil)
	ta.src.Update("spotify", "playing", map[string]string{"title": "Song"})
	ta.src.dropDead()
	ta.src.persist()
	r := restartSources(t)
	if r.src.Active() != "spotify" || !r.mix.Muted("tidal") || r.src.List()[0].Title == "" && r.src.List()[1].Title == "" {
		t.Fatalf("aktiv %q, stumm %v, %+v", r.src.Active(), r.mix.MutedList(), r.src.List())
	}
	r.src.Update("tidal", "playing", nil) // die Suche findet es wieder: kein neuer Anfang
	if !r.mix.Muted("tidal") {
		t.Fatal("Tidal ist nach dem Neustart zu hören")
	}
	r.src.Update("spotify", "idle", nil)
	r.at("2026-10-01 20:00:10")
	if r.src.tick(); r.mix.Muted("tidal") {
		t.Fatal("Spotify ist zu Ende, Tidal bleibt stumm")
	}
	// angehalten: bleibt es, und Play setzt es fort
	ta.src.Hold()
	ta.src.persist()
	r = restartSources(t)
	if !r.mix.Muted("spotify") || len(r.src.heldPlaying()) != 1 {
		t.Fatalf("Pause nach dem Neustart vergessen: %v %v", r.mix.MutedList(), r.src.heldPlaying())
	}
	// der Dienst ist inzwischen ein anderer
	os.WriteFile(filepath.Join(runDir, "afterparty-svc-librespot.pid"), []byte(strconv.Itoa(os.Getppid())), 0o600)
	if r = restartSources(t); r.src.Active() == "spotify" {
		t.Fatal("Spotify gilt als spielend, obwohl sein Dienst neu ist")
	}
}

// Bluetooth aus Home Assistant angehalten, dann das Handy getrennt: Music Assistant dahinter kommt wieder, aber nicht
// schon durch die Pause.
func TestBluetoothGoneReleasesOthers(t *testing.T) {
	ta, _ := sendspinApp(t, nil)
	ta.src.Update("bluetooth", "playing", nil)
	ta.src.Hold()
	ta.src.Update("bluetooth", "paused", nil)
	ta.at("2026-10-01 22:05:00")
	if ta.src.tick(); !ta.mix.Muted("sendspin") {
		t.Fatal("die Pause selbst hat Music Assistant hörbar gemacht")
	}
	ta.src.Update("bluetooth", "idle", nil)
	ta.at("2026-10-01 22:05:10")
	if ta.src.tick(); ta.mix.Muted("sendspin") {
		t.Fatal("Handy getrennt, Music Assistant bleibt stumm")
	}
}

func TestAirplaySlider(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	ta.vol.SetVolume(20)
	step := func(db string, want int, muted bool) {
		t.Helper()
		ta.src.airplayEvent([]string{"volume", db})
		if _, m, _ := ta.vol.Get(); ta.vol.level() != want || m != muted {
			t.Fatalf("%s dB: %d %% stumm %v, erwartet %d %v", db, ta.vol.level(), m, want, muted)
		}
	}
	step("-3", 20, false)  // 90 %: Anfang der Sitzung, nur der Bezug
	step("-6", 17, false)  // 80 %
	step("-144", 17, true) // stumm ist kein Pegel
	step("-6", 17, false)
	ta.src.airplayEvent([]string{"idle"})
	step("0", 17, false) // nächste Sitzung
}

// Spotify endete während des Neustarts, sein Ereignis ging verloren: nach 10 s ohne Wiedergabegerät ist es zu Ende.
func TestEndedDuringRestart(t *testing.T) {
	for _, plays := range []bool{false, true} {
		ta := newTestApp(t, "2026-10-01 20:00:00")
		ta.src.Update("spotify", "playing", nil)
		ta.src.unsure["spotify"] = ta.now
		ta.src.confirm(map[string]bool{"spotify": plays})
		ta.at("2026-10-01 20:00:11")
		ta.src.confirm(nil)
		if on := ta.src.Active() == "spotify"; on != plays {
			t.Fatalf("Gerät offen %v, spielt %v", plays, on)
		}
	}
}

func TestStoppedCastDoesNotBlockPlay(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	ta.src.Update("cast", "playing", nil)
	ta.src.Hold()
	ta.src.Update("cast", "paused", nil)
	if h := ta.src.heldPlaying(); len(h) != 0 {
		t.Fatal(h)
	}
}
