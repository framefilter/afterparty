package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// Status, solange Teile (WLAN, System, Bluetooth, Uhr, MQTT, Dienste) noch keine Abfrage haben: Antwort mit leeren
// Werten (unbekannt) statt Absturz. Gefunden mit einer Test-App ohne diese Teile; GET /api/status brach dort mit
// "nil pointer dereference" ab (vom HTTP-Server abgefangen).
func TestStatusWithoutProviders(t *testing.T) {
	ta := newTestApp(t, "2026-01-01 12:00:00")
	ts := loadTokens(filepath.Join(t.TempDir(), "tokens.json"))
	full, _, _ := ts.Create("Test", "full")
	w := &webServer{app: ta.app, login: newLoginState(hashPassword("geheim1")), tokens: ts}
	srv := httptest.NewServer(w.routes())
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/api/status", nil)
	req.Header.Set("Authorization", "Bearer "+full)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/status: %v", err)
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatalf("GET /api/status: %d", r.StatusCode)
	}
	s := w.status()
	if s.Wifi.RSSI != 0 || s.Wifi.Good || s.MQTT || len(s.Sys.Services) != 0 {
		t.Errorf("ohne Abfrage nicht leer: %+v %v %v", s.Wifi, s.MQTT, s.Sys.Services)
	}
}

// Ohne Feiertage: kein Feld im Status, keine Regionen in den Einstellungen.
func TestNoHolidayFields(t *testing.T) {
	ta := newTestApp(t, "2026-10-03 12:00:00")
	w := &webServer{app: ta.app}
	st, _ := json.Marshal(w.status())
	set, _ := json.Marshal(w.settings())
	if strings.Contains(string(st), `"holiday"`) || strings.Contains(string(set), "olidayRegions") {
		t.Fatalf("Feiertage noch da:\n%s\n%s", st, set)
	}
}
