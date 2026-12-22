package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"afterparty/esphomeapi"
)

// btServices: Dienstverzeichnis mit der Gruppe bluetooth (Vorgabe an) wie auf dem Invoke.
func btServices(t *testing.T) {
	servicesDir = filepath.Join(t.TempDir(), "svc")
	t.Cleanup(func() { servicesDir = "/data/afterparty/services" })
	os.MkdirAll(servicesDir, 0o755)
	os.WriteFile(filepath.Join(servicesDir, "bluetooth-1-bluetoothd.sh"),
		[]byte("#!/bin/sh\n# title: Bluetooth\n# group: bluetooth\n# process: bluetoothd\n# default: on\n"), 0o755)
}

func switchState(t *testing.T, s *esphomeSvc, id string) (bool, bool) {
	t.Helper()
	for _, e := range s.entities() {
		if sw, ok := e.info.(*esphomeapi.ListEntitiesSwitchResponse); ok && sw.ObjectID == id {
			return e.state().(*esphomeapi.SwitchStateResponse).State, true
		}
	}
	return false, false
}

// Schalter "Bluetooth" in Home Assistant: zeigt SERVICE_BLUETOOTH, schaltet über denselben Weg wie die
// Weboberfläche (Konfiguration, Hook sofort wecken). Aus: Kopplung lässt sich nicht öffnen.
func TestBluetoothSwitch(t *testing.T) {
	btServices(t) // vor dem Start: der Server liest die Dienste
	ta, s := esphomeSetup(t, "")
	woke := 0
	ta.wakeHook = func() { woke++ }
	if on, ok := switchState(t, s, "bluetooth"); !ok || !on {
		t.Fatalf("Schalter fehlt oder aus (Vorgabe an): %v %v", on, ok)
	}
	led := &fakeLED{}
	ta.app.led = led
	ta.btFn = func() btState { return btState{Open: true} }
	ch := subBus(ta)
	s.switchCommand(&esphomeapi.SwitchCommandRequest{Key: esphomeKey("bluetooth"), State: false})
	if v := ta.cfg.Get("SERVICE_BLUETOOTH", ""); v != "off" || woke != 1 {
		t.Fatalf("aus: SERVICE_BLUETOOTH=%q, Hook geweckt %d", v, woke)
	}
	wantPairing(t, ch, pairClose)
	if led.offs != 1 {
		t.Fatalf("Ring nicht aus: %d", led.offs)
	}
	ta.btFn = func() btState { return btState{} }
	if on, _ := switchState(t, s, "bluetooth"); on {
		t.Fatal("Zustand bleibt an")
	}
	if err := ta.Pair(pairOpen); err == nil {
		t.Fatal("Kopplung bei ausgeschaltetem Bluetooth geöffnet")
	}
	s.switchCommand(&esphomeapi.SwitchCommandRequest{Key: esphomeKey("bluetooth"), State: true})
	if v := ta.cfg.Get("SERVICE_BLUETOOTH", ""); v != "on" || woke != 2 {
		t.Fatalf("an: SERVICE_BLUETOOTH=%q, Hook geweckt %d", v, woke)
	}
	if err := ta.Pair(pairOpen); err != nil {
		t.Fatal(err)
	}
}

// Ohne Bluetooth-Dienste (Zielgerät ohne Bluetooth) gibt es keinen Schalter.
func TestBluetoothSwitchNeedsTheGroup(t *testing.T) {
	servicesDir = t.TempDir()
	t.Cleanup(func() { servicesDir = "/data/afterparty/services" })
	_, s := esphomeSetup(t, "")
	if _, ok := switchState(t, s, "bluetooth"); ok {
		t.Fatal("Schalter ohne Bluetooth-Dienste")
	}
}

// Rückmeldung wie die Hersteller-Software: Fenster offen = Muster der Einrichtung (wiederholt) und Pairing-Ton,
// verbunden = Muster und Ton "verbunden", zu = Ring aus.
func TestBluetoothCues(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	old := hw
	hw = targets["invoke"]
	t.Cleanup(func() { hw = old })
	led := &fakeLED{}
	ta.app.led = led
	var played []string
	ta.playCue = func(path string) { played = append(played, path) }
	if invokeAnimations["bt_pairing"] != "L_302_d_wifisetup" || invokeAnimations["bt_connected"] != "L_402b_o_apconnected" {
		t.Fatalf("Muster: %v", invokeAnimations)
	}
	ta.cue("bt_pairing", true)
	ta.cue("bt_connected", false)
	ta.cue("bt_closed", false)
	if len(led.anims) != 2 || led.anims[0] != "bt_pairing" || led.anims[1] != "bt_connected" || led.offs != 1 {
		t.Fatalf("Ring: %v, aus %d", led.anims, led.offs)
	}
	want := []string{"/usr/share/sounds/podium/S_307_d_btpairing.wav", "/usr/share/sounds/podium/S_308_d_btconnected.wav"}
	if len(played) != 2 || played[0] != want[0] || played[1] != want[1] {
		t.Fatalf("Töne: %v", played)
	}
}

// Abbruch durch den zweiten Druck: Ring aus und der Ausstiegston der Einrichtung (die Hersteller-Software hat für
// den Abbruch keinen; ihr Kopplungston ist der Einstiegston der Einrichtung). Ablauf (bt_closed) bleibt still.
func TestBluetoothCancelCue(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	old := hw
	hw = targets["invoke"]
	t.Cleanup(func() { hw = old })
	led := &fakeLED{}
	ta.app.led = led
	var played []string
	ta.playCue = func(path string) { played = append(played, path) }
	ta.cue("bt_pairing", true)
	ta.cue("bt_cancelled", false)
	ta.cue("bt_pairing", true)
	ta.cue("bt_closed", false)
	if len(led.anims) != 2 || led.offs != 2 {
		t.Fatalf("Ring: %v, aus %d", led.anims, led.offs)
	}
	want := []string{"/usr/share/sounds/podium/S_307_d_btpairing.wav", "/usr/share/sounds/podium/S_304_d_exitwifisetup.wav",
		"/usr/share/sounds/podium/S_307_d_btpairing.wav"}
	if !slices.Equal(played, want) {
		t.Fatalf("Töne: %v", played)
	}
}
