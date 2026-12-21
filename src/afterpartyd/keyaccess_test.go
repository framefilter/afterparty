package main

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// keyServer: Testserver mit allen Routen, einem Schlüssel "read" und einem "full"
func keyServer(t *testing.T) (*testApp, *httptest.Server, string, string) {
	t.Helper()
	ta := newTestApp(t, "2026-01-01 12:00:00")
	ts := loadTokens(filepath.Join(t.TempDir(), "tokens.json"))
	full, _, _ := ts.Create("Home Assistant", "full")
	ro, _, _ := ts.Create("Prometheus", "read")
	w := &webServer{app: ta.app, login: newLoginState(hashPassword("geheim1")), tokens: ts}
	srv := httptest.NewServer(w.routes())
	t.Cleanup(srv.Close)
	return ta, srv, full, ro
}

func keyDo(t *testing.T, srv *httptest.Server, method, path, tok, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

// M-3: Ein Schlüssel "read" (Prometheus, Skripte) sieht keine privaten Adressen: Kalender (ICS), Podcasts,
// TTS-Adresse, Home Assistant, Sender, Weck-Streams, Ort. Namen bleiben (die Integration liest Sendernamen).
func TestReadKeySettingsRedacted(t *testing.T) {
	ta, srv, full, ro := keyServer(t)
	secret := []string{"cal.example/privat-abc.ics", "feeds.example/pod.xml", "tts.example/say", "ha.example:8123",
		"radio.example/stream", "music.example/wake.mp3", "Musterstadt", "52.123", "13.456"}
	ta.st.Update(func(s *Settings) {
		s.Radio = []Preset{{Name: "Mein Sender", URL: "http://radio.example/stream"}}
		s.Alarms = []Alarm{{ID: "a1", Time: "07:00", Source: "url:http://music.example/wake.mp3"}}
		s.HA.URL = "http://ha.example:8123"
		s.Briefing.Place, s.Briefing.Lat, s.Briefing.Lon = "Musterstadt", 52.123, 13.456
		s.Briefing.TTS, s.Briefing.TTSURL = "url", "http://tts.example/say?t={text}"
		s.Briefing.Items = []BriefItem{{Type: "calendar", Name: "Familie", URL: "https://cal.example/privat-abc.ics"},
			{Type: "podcast", Name: "Pod", URL: "https://feeds.example/pod.xml"}}
	})
	code, body := keyDo(t, srv, "GET", "/api/settings", ro, "")
	if code != 200 {
		t.Fatalf("read: %d %s", code, body)
	}
	for _, s := range secret {
		if strings.Contains(body, s) {
			t.Errorf("Schlüssel read sieht %q", s)
		}
	}
	if !strings.Contains(body, "Mein Sender") {
		t.Error("Namen fehlen")
	}
	if code, body = keyDo(t, srv, "GET", "/api/settings", full, ""); code != 200 || !strings.Contains(body, "radio.example/stream") {
		t.Fatalf("full: %d", code)
	}
	// Status und Metriken bleiben für den Schlüssel "read" erreichbar, der Status nur in der erlaubten Ansicht
	if code, body = keyDo(t, srv, "GET", "/api/status", ro, ""); code != 200 || !strings.Contains(body, `"volume"`) ||
		strings.Contains(body, `"ssid"`) || strings.Contains(body, `"gateway"`) {
		t.Fatalf("status read: %d %s", code, body)
	}
	if code, _ = keyDo(t, srv, "GET", "/metrics", ro, ""); code != 200 {
		t.Fatalf("metrics read: %d", code)
	}
	for _, p := range []string{"/api/events", "/api/sounds", "/api/update", "/api/briefing/geocode?q=x", "/api/radio/search?q=x"} {
		if code, _ = keyDo(t, srv, "GET", p, ro, ""); code != 403 {
			t.Errorf("%s mit Schlüssel read: %d", p, code)
		}
	}
}

// SEC-4: Vorlagen für Home Assistant (laufen mit dem Administrator-Token) und die TTS-Adresse (bekommt den Text)
// ändert nur eine angemeldete Sitzung; ein Schlüssel "full" darf den Rest des Briefings weiter ändern.
func TestKeyCannotChangeBriefingHA(t *testing.T) {
	ta, srv, full, _ := keyServer(t)
	ta.st.Update(func(s *Settings) {
		s.Briefing.Items = []BriefItem{{Type: "ha", On: true, Text: "{{ states('sensor.a') }}"}}
	})
	put := func(body string) int {
		code, _ := keyDo(t, srv, "PUT", "/api/settings/briefing", full, body)
		return code
	}
	if c := put(`{"lang":"de","items":[{"type":"ha","on":true,"text":"{{ states('sensor.a') }}"},{"type":"ha","on":true,"text":"{{ states.person }}"}]}`); c == 200 {
		t.Error("neue Vorlage mit Schlüssel angenommen")
	}
	if c := put(`{"lang":"de","items":[{"type":"ha","on":true,"text":"{{ 1 }}"}]}`); c == 200 {
		t.Error("geänderte Vorlage mit Schlüssel angenommen")
	}
	if c := put(`{"lang":"de","tts":"url","ttsUrl":"http://evil.example/?t={text}","items":[{"type":"ha","on":true,"text":"{{ states('sensor.a') }}"}]}`); c == 200 {
		t.Error("TTS-Adresse mit Schlüssel angenommen")
	}
	if got := ta.st.Snapshot().Briefing; len(got.Items) != 1 || got.Items[0].Text != "{{ states('sensor.a') }}" || got.TTSURL != "" {
		t.Fatalf("trotzdem geändert: %+v", got)
	}
	if c := put(`{"lang":"en","place":"Irgendwo","items":[{"type":"ha","on":false,"text":"{{ states('sensor.a') }}"}]}`); c != 200 {
		t.Errorf("Rest des Briefings mit Schlüssel: %d", c)
	}
	if got := ta.st.Snapshot().Briefing; got.Lang != "en" || got.Items[0].On {
		t.Fatalf("nicht übernommen: %+v", got)
	}
}

// SEC-3: Diagnosepaket, Protokolle und Syslog-Ziel nur mit Sitzung (Protokolle können Adressen und Namen enthalten).
func TestDiagAndLogsSessionOnly(t *testing.T) {
	_, srv, full, ro := keyServer(t)
	for _, p := range []string{"/api/diag", "/api/logs", "/api/logs/names", "/api/logs/stream", "/api/settings/syslog"} {
		for _, k := range []string{ro, full} {
			if code, _ := keyDo(t, srv, "GET", p, k, ""); code != http.StatusForbidden {
				t.Errorf("%s mit Schlüssel: %d", p, code)
			}
		}
	}
}

// SEC-3: Ein erzeugtes Passwort steht nie im Protokoll, sondern einmal in einer Datei nur für root; solange es gilt,
// meldet die Oberfläche das Standardpasswort. Ein eigenes Passwort löscht die Datei.
func TestGeneratedPasswordNotLogged(t *testing.T) {
	dir := t.TempDir()
	cfg := &shellConfig{path: filepath.Join(dir, "config")}
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	hash := ensurePassword(cfg)
	f := initialPasswordFile(cfg)
	b, err := os.ReadFile(f)
	pw := strings.TrimSpace(string(b))
	if err != nil || len(pw) < 12 || !verifyPassword(pw, hash) {
		t.Fatalf("Datei: %v %q", err, pw)
	}
	if fi, _ := os.Stat(f); fi.Mode().Perm() != 0o600 {
		t.Fatalf("Rechte %v", fi.Mode().Perm())
	}
	if strings.Contains(buf.String(), pw) || !strings.Contains(buf.String(), f) {
		t.Fatalf("Protokoll: %q", buf.String())
	}
	if !generatedPasswordActive(cfg) {
		t.Fatal("Standardpasswort nicht gemeldet")
	}
	if h := ensurePassword(cfg); h != hash {
		t.Fatal("zweiter Start erzeugt ein neues Passwort")
	}
	if _, err := storePassword(cfg, "eigenes-passwort-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f); err == nil || generatedPasswordActive(cfg) {
		t.Fatal("Datei bleibt nach eigenem Passwort")
	}
}
