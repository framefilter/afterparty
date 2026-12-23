package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// eraseWebServer: alle Routen, Passwort "geheim1", ein Schlüssel "full"; dataDir mit Paketliste (darf gelöscht
// werden). spawned zählt gestartete Läufe (nur aufgezeichnet).
func eraseWebServer(t *testing.T) (*webServer, *httptest.Server, string, *int) {
	t.Helper()
	ta := newTestApp(t, "2026-01-01 12:00:00")
	oldDir, oldSpawn, oldSleep := dataDir, eraseSpawn, sleepFn
	dataDir = t.TempDir()
	spawned := 0
	eraseSpawn = func() error { spawned++; return nil }
	sleepFn = func(time.Duration) {}
	t.Cleanup(func() { dataDir, eraseSpawn, sleepFn = oldDir, oldSpawn, oldSleep })
	os.MkdirAll(filepath.Join(dataDir, "lib"), 0o755)
	os.WriteFile(filepath.Join(dataDir, manifestRel), []byte("0 755 ./bin/afterpartyd\n0 755 ./hook.sh\n"), 0o644)
	ts := loadTokens(filepath.Join(t.TempDir(), "tokens.json"))
	full, _, _ := ts.Create("Home Assistant", "full")
	w := &webServer{app: ta.app, login: newLoginState(hashPassword("geheim1")), tokens: ts}
	w.login.verify = func(pw, h string) bool { return verifyPassword(pw, h) }
	srv := httptest.NewServer(w.routes())
	t.Cleanup(srv.Close)
	return w, srv, full, &spawned
}

func postJSON(t *testing.T, srv *httptest.Server, path, body string, mod func(*http.Request)) (int, string, *http.Response) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if mod != nil {
		mod(req)
	}
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b), r
}

func sessionFor(t *testing.T, srv *httptest.Server) *http.Cookie {
	t.Helper()
	code, _, r := postJSON(t, srv, "/api/login", `{"password":"geheim1"}`, nil)
	if code != 200 || len(r.Cookies()) == 0 {
		t.Fatalf("Anmeldung: %d", code)
	}
	return r.Cookies()[0]
}

// Nur mit Sitzung und dem aktuellen Passwort; ein API-Schlüssel (Home Assistant) kann es nie.
func TestEraseWebNeedsSessionAndPassword(t *testing.T) {
	_, srv, full, spawned := eraseWebServer(t)
	if code, _, _ := postJSON(t, srv, "/api/system/erase", `{"password":"geheim1"}`, nil); code != 401 {
		t.Fatalf("ohne Anmeldung: %d", code)
	}
	bearer := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+full) }
	if code, _, _ := postJSON(t, srv, "/api/system/erase", `{"password":"geheim1"}`, bearer); code != 403 {
		t.Fatalf("mit API-Schlüssel: %d", code)
	}
	c := sessionFor(t, srv)
	withSession := func(r *http.Request) { r.AddCookie(c) }
	for _, body := range []string{`{}`, `{"password":"falsch1"}`} {
		if code, b, _ := postJSON(t, srv, "/api/system/erase", body, withSession); code != 400 || !strings.Contains(b, "wrong password") {
			t.Fatalf("%s: %d %s", body, code, b)
		}
	}
	foreign := func(r *http.Request) { r.AddCookie(c); r.Header.Set("Origin", "http://evil.example") }
	if code, _, _ := postJSON(t, srv, "/api/system/erase", `{"password":"geheim1"}`, foreign); code != 403 {
		t.Fatalf("fremde Herkunft: %d", code)
	}
	if *spawned != 0 {
		t.Fatal("ohne Berechtigung gestartet")
	}
	if code, b, _ := postJSON(t, srv, "/api/system/erase", `{"password":"geheim1"}`, withSession); code != 200 || *spawned != 1 {
		t.Fatalf("mit Passwort: %d %s", code, b)
	}
	if ph, _, ok := readEraseMarker(dataDir); !ok || ph != "files" {
		t.Fatal("Merker fehlt")
	}
	// ein zweites Mal: läuft schon
	if code, b, _ := postJSON(t, srv, "/api/system/erase", `{"password":"geheim1"}`, withSession); code != 400 || !strings.Contains(b, eraseLabelEn) || *spawned != 1 {
		t.Fatalf("zweimal: %d %s", code, b)
	}
}

// Fehlversuche werden gebremst wie die Anmeldung (danach gesperrt, auch mit dem richtigen Passwort).
func TestEraseWebPasswordIsRateLimited(t *testing.T) {
	_, srv, _, spawned := eraseWebServer(t)
	c := sessionFor(t, srv)
	withSession := func(r *http.Request) { r.AddCookie(c) }
	for i := 0; i < maxFailures; i++ {
		postJSON(t, srv, "/api/system/erase", `{"password":"falsch1"}`, withSession)
	}
	if code, b, _ := postJSON(t, srv, "/api/system/erase", `{"password":"geheim1"}`, withSession); code != 400 || !strings.Contains(b, "too many attempts") || *spawned != 0 {
		t.Fatalf("nach %d Fehlversuchen: %d %s", maxFailures, code, b)
	}
}

// Während eines Updates nicht.
func TestEraseWebRefusedDuringUpdate(t *testing.T) {
	_, srv, _, spawned := eraseWebServer(t)
	c := sessionFor(t, srv)
	os.WriteFile(filepath.Join(dataDir, "update-applying"), nil, 0o644)
	if code, b, _ := postJSON(t, srv, "/api/system/erase", `{"password":"geheim1"}`, func(r *http.Request) { r.AddCookie(c) }); code != 400 || *spawned != 0 {
		t.Fatalf("während des Updates: %d %s", code, b)
	}
}

// Nach dem Löschen: kein Passwort, die Anmeldeseite setzt das erste einmal und meldet an.
func TestFirstPasswordAfterErase(t *testing.T) {
	w, srv, full, _ := eraseWebServer(t)
	cfg := w.app.cfg
	os.WriteFile(passwordOpenFile(cfg), nil, 0o600)
	if h := ensurePassword(cfg); h != "" {
		t.Fatal("Passwort erzeugt, obwohl die Anmeldeseite eines setzen soll")
	}
	if _, err := os.Stat(initialPasswordFile(cfg)); err == nil {
		t.Fatal("erzeugtes Passwort abgelegt")
	}
	w.login.setHash("")
	r, _ := http.Get(srv.URL + "/api/first-password")
	var st struct{ Open bool }
	json.NewDecoder(r.Body).Decode(&st)
	r.Body.Close()
	if !st.Open {
		t.Fatal("Anmeldeseite bietet kein neues Passwort an")
	}
	if code, _, _ := postJSON(t, srv, "/api/first-password", `{"password":"neu123"}`, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+full) }); code != 403 {
		t.Fatalf("mit API-Schlüssel: %d", code)
	}
	if code, _, _ := postJSON(t, srv, "/api/first-password", `{"password":"kurz"}`, nil); code != 400 {
		t.Fatalf("zu kurz: %d", code)
	}
	code, _, resp := postJSON(t, srv, "/api/first-password", `{"password":"neu123"}`, nil)
	if code != 200 || len(resp.Cookies()) == 0 {
		t.Fatalf("erstes Passwort: %d", code)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/api/status", nil)
	req.AddCookie(resp.Cookies()[0])
	if r2, _ := http.DefaultClient.Do(req); r2.StatusCode != 200 {
		t.Fatalf("danach angemeldet: %d", r2.StatusCode)
	}
	if !verifyPassword("neu123", cfg.Get("WEB_PASSWORD_HASH", "")) || passwordOpen(cfg) {
		t.Fatal("Passwort nicht gespeichert oder Merker liegt noch")
	}
	// nur einmal
	if code, _, _ := postJSON(t, srv, "/api/first-password", `{"password":"fremd99"}`, nil); code != 409 {
		t.Fatalf("zweites Mal: %d", code)
	}
}

// Ohne Merker gibt es kein erstes Passwort, auch nicht ohne Hash.
func TestFirstPasswordOnlyAfterErase(t *testing.T) {
	w, srv, _, _ := eraseWebServer(t)
	w.login.setHash("")
	if code, _, _ := postJSON(t, srv, "/api/first-password", `{"password":"neu123"}`, nil); code != 409 {
		t.Fatalf("ohne Merker: %d", code)
	}
}

// Nicht über den Einrichtungs-Zugangspunkt (offen für jeden in Reichweite).
func TestFirstPasswordNotFromTheSetupNetwork(t *testing.T) {
	req := httptest.NewRequest("POST", "/api/first-password", nil)
	at := func(addr string) *http.Request {
		a, _ := net.ResolveTCPAddr("tcp", addr)
		return req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, net.Addr(a)))
	}
	if !fromSetupNet(at("192.168.43.1:80")) || fromSetupNet(at("10.0.0.3:80")) || fromSetupNet(req) {
		t.Fatal("Einrichtungsnetz falsch erkannt")
	}
}
