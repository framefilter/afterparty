package main

import (
	"testing"
	"time"

	"afterparty/esphomeapi"
)

// Zustände an Home Assistant: nur Änderungen; das WLAN-Signal erst ab 3 dB Unterschied oder nach 5 Minuten. Eine Stunde
// mit schwankendem Signal (wie im Betrieb, Prüfung alle 30 s) darf die Datenbank von Home Assistant nicht füllen.
func TestESPHomeStateRate(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.sysFn = func() sysStatus { return sysStatus{TempC: 51} }
	ta.btFn = func() btState { return btState{} }
	rssi := -50
	ta.wifiFn = func() wifiStatus { return wifiStatus{RSSI: rssi} }
	s := newESPHome(ta.app)
	s.mac = "02:00:00:00:00:01"
	s.changedStates() // erster Stand
	wifi := esphomeKey("wifi_signal")
	count := func() (n, other int) {
		ch, _ := s.changedStates()
		for _, m := range ch {
			if st, ok := m.(*esphomeapi.SensorStateResponse); ok && st.Key == wifi {
				n++
			} else {
				other++
			}
		}
		return
	}
	sent, others := 0, 0
	for i := 0; i < 120; i++ { // eine Stunde, alle 30 s, Signal pendelt zwischen -51 und -49 (2 dB)
		ta.now = ta.now.Add(30 * time.Second)
		rssi = -50 + []int{0, 1, 0, -1}[i%4]
		n, o := count()
		sent, others = sent+n, others+o
	}
	if sent > 13 || sent < 11 || others != 0 {
		t.Fatalf("eine Stunde: %d Meldungen zum Signal (erwartet etwa 12, alle 5 Minuten), %d andere", sent, others)
	}
	ta.now = ta.now.Add(30 * time.Second)
	rssi = -70 // deutliche Änderung: sofort
	if n, _ := count(); n != 1 {
		t.Fatalf("Sprung um 20 dB: %d Meldungen", n)
	}
	rssi = -71
	ta.now = ta.now.Add(30 * time.Second)
	if n, _ := count(); n != 0 {
		t.Fatalf("1 dB: %d Meldungen", n)
	}
	rssi = 0 // kein Wert mehr: sofort melden
	if n, _ := count(); n != 1 {
		t.Fatalf("Signal weg: %d Meldungen", n)
	}
}
