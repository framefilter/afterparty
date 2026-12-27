package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"afterparty/esphomeapi"
)

func flip(s *esphomeSvc, id string, on bool) {
	s.switchCommand(&esphomeapi.SwitchCommandRequest{Key: esphomeKey(id), State: on})
}

// musicServices: Dienste wie auf dem Lautsprecher; Cast ohne sein Programm.
func musicServices(t *testing.T) {
	btServices(t)
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
	os.MkdirAll(filepath.Join(dataDir, "bin"), 0o755)
	for name, text := range map[string]string{
		"librespot":       "# group: spotify\n# requires: testspot, sh\n# default: on\n",
		"shairport":       "# group: airplay\n# requires: testair\n# default: on\n",
		"snapclient":      "# group: snapcast\n# requires: missing-a|testsnap\n# default: off\n",
		"castrecv":        "# group: cast\n# requires: missing-b\n# default: off\n", // Programm nicht da
		"tidal-3-connect": "# group: tidal\n# default: on\n",
		"afterpartyd":     "# group: core\n",
	} {
		os.WriteFile(filepath.Join(servicesDir, name+".sh"), []byte("#!/bin/sh\n"+text), 0o755)
	}
	for _, p := range []string{"testspot", "testair", "testsnap"} {
		os.WriteFile(filepath.Join(dataDir, "bin", p), []byte("#!/bin/sh\n"), 0o755)
	}
}

// Jeder Musikdienst, der auf dem Lautsprecher ist, hat einen Schalter in Home Assistant: über denselben Weg wie die
// Weboberfläche (Konfiguration, Hook sofort wecken).
func TestServiceSwitches(t *testing.T) {
	musicServices(t)
	ta, s := esphomeSetup(t, "")
	woke := 0
	ta.wakeHook = func() { woke++ }
	for id, want := range map[string]bool{"service_spotify": true, "service_airplay": true, "service_snapcast": false, "service_tidal": true} {
		if on, ok := switchState(t, s, id); !ok || on != want {
			t.Errorf("%s: an %v, da %v; soll an %v", id, on, ok, want)
		}
	}
	for _, id := range []string{"service_cast", "service_upnp", "service_core", "service_bluetooth"} {
		if _, ok := switchState(t, s, id); ok {
			t.Errorf("%s: Schalter ohne Dienst oder doppelt", id)
		}
	}
	flip(s, "service_airplay", false)
	if a, b := ta.cfg.Get("SERVICE_AIRPLAY", ""), ta.cfg.Get("AIRPLAY", ""); a != "off" || b != "off" || woke != 1 {
		t.Fatalf("aus: SERVICE_AIRPLAY=%q AIRPLAY=%q, Hook geweckt %d", a, b, woke)
	}
	flip(s, "service_snapcast", true)
	if on, _ := switchState(t, s, "service_snapcast"); !on || ta.cfg.Get("SERVICE_SNAPCAST", "") != "on" || woke != 2 {
		t.Fatal("Snapcast nicht eingeschaltet")
	}
	flip(s, "service_cast", true) // ohne Schalter: nichts
	if v := ta.cfg.Get("SERVICE_CAST", ""); v != "" || woke != 2 {
		t.Fatalf("Cast ohne Programm eingeschaltet: %q", v)
	}
}

// SSH aus Home Assistant: Vorgabe an, aus schließt der Hook den Port und beendet den Dienst.
func TestSSHSwitch(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	woke := 0
	ta.wakeHook = func() { woke++ }
	if on, ok := switchState(t, s, "ssh"); !ok || !on {
		t.Fatalf("Vorgabe: an %v, da %v", on, ok)
	}
	flip(s, "ssh", false)
	if on, _ := switchState(t, s, "ssh"); on || ta.cfg.Get("SSH", "") != "off" || woke != 1 {
		t.Fatalf("aus: SSH=%q, Hook geweckt %d", ta.cfg.Get("SSH", ""), woke)
	}
	flip(s, "ssh", true)
	if on, _ := switchState(t, s, "ssh"); !on || ta.cfg.Get("SSH", "") != "on" || woke != 2 {
		t.Fatalf("an: SSH=%q, Hook geweckt %d", ta.cfg.Get("SSH", ""), woke)
	}
}

// Trennt man Home Assistant auf der Weboberfläche, gäbe es keinen Schalter für SSH mehr: dann geht es wieder an.
func TestSSHBackOnWithoutHomeAssistant(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	link := func(l string) {
		r := httptest.NewRequest("PUT", "/api/settings/haLink", strings.NewReader(`{"link":"`+l+`"}`))
		if err := (&webServer{app: s.a}).putSettings("haLink", r); err != nil {
			t.Fatal(err)
		}
	}
	flip(s, "ssh", false)
	link("esphome")
	if ta.app.sshOn() {
		t.Fatal("mit Home Assistant eingeschaltet")
	}
	link("none")
	if !ta.app.sshOn() {
		t.Fatal("SSH bleibt aus, ohne dass es noch einen Schalter gibt")
	}
}
