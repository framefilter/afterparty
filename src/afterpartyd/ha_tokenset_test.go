package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// Die Oberfläche erfährt nur, ob ein Token von Home Assistant hinterlegt ist (tokenSet), nie das Token selbst: Ohne
// Token fragt sie die Auswahllisten (GET /api/ha/options) gar nicht erst ab.
func TestHATokenSetInSettings(t *testing.T) {
	ta := newTestApp(t, "2026-01-01 12:00:00")
	ts := loadTokens(filepath.Join(t.TempDir(), "tokens.json"))
	full, _, _ := ts.Create("test", "full")
	w := &webServer{app: ta.app, login: newLoginState(hashPassword("geheim1")), tokens: ts}
	srv := httptest.NewServer(w.routes())
	defer srv.Close()
	get := func() (map[string]any, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", srv.URL+"/api/settings", nil)
		req.Header.Set("Authorization", "Bearer "+full)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		var v struct {
			Settings struct {
				HA map[string]any `json:"homeAssistant"`
			} `json:"settings"`
		}
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err, string(b))
		}
		return v.Settings.HA, string(b)
	}
	ta.st.Update(func(s *Settings) { s.HA = HASettings{URL: "http://192.0.2.5:8123"} })
	if ha, _ := get(); ha["tokenSet"] == true {
		t.Fatalf("ohne Token: %v", ha)
	}
	ta.st.Update(func(s *Settings) { s.HA.Token = "geheimes-token-123" })
	ha, raw := get()
	if ha["tokenSet"] != true {
		t.Fatalf("mit Token: %v", ha)
	}
	if strings.Contains(raw, "geheimes-token-123") || ha["token"] != "" {
		t.Fatal("Token an die Oberfläche geschickt")
	}
	// tokenSet ist nur eine Anzeige: weder gespeichert noch vom Browser zu setzen
	if s := ta.st.Snapshot(); s.HA.TokenSet {
		t.Fatal("tokenSet in den gespeicherten Einstellungen")
	}
	// (direkt über den Abschnitt: die Adresse von Home Assistant setzt nur eine angemeldete Sitzung, kein API-Schlüssel)
	put := httptest.NewRequest("PUT", "/api/settings/homeAssistant", strings.NewReader(`{"url":"http://192.0.2.9:8123","tokenSet":true}`))
	if err := putHASettings(w, put); err != nil {
		t.Fatal(err)
	}
	if s := ta.st.Snapshot(); s.HA.TokenSet || s.HA.URL != "http://192.0.2.9:8123" || s.HA.Token != "" {
		t.Fatalf("nach PUT: %+v", s.HA)
	}
	if ha, _ := get(); ha["tokenSet"] == true {
		t.Fatal("neue Adresse ohne Token gilt als eingerichtet")
	}
}
