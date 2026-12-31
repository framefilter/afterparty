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
	oldSelf := fromSpeaker
	fromSpeaker = func(*http.Request) bool { return false } // the tests run on one computer
	t.Cleanup(func() { fromSpeaker = oldSelf })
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
	w.app.first.allow("127.0.0.1", time.Now())
	w.app.first.takesPress("mic", time.Now())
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

// Nicht über den Einrichtungs-Zugangspunkt (offen für jeden in Reichweite): weder die eigene Adresse noch die
// Gegenstelle darf dort liegen; was sich nicht lesen lässt, gilt als von dort.
func TestFirstPasswordNotFromTheSetupNetwork(t *testing.T) {
	at := func(local, remote string) *http.Request {
		req := httptest.NewRequest("POST", "/api/first-password", nil)
		req.RemoteAddr = remote
		if local == "" {
			return req
		}
		a, _ := net.ResolveTCPAddr("tcp", local)
		return req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, net.Addr(a)))
	}
	for _, c := range []struct {
		local, remote string
		setup         bool
	}{
		{"192.168.43.1:80", "192.168.43.5:4000", true},
		{"10.0.0.3:80", "192.168.43.5:4000", true},
		{"10.0.0.3:80", "10.0.0.9:4000", false},
		{"10.0.0.3:80", "kaputt", true},
		{"", "10.0.0.9:4000", true},
	} {
		if got := fromSetupNet(at(c.local, c.remote)); got != c.setup {
			t.Errorf("%s von %s: %v", c.local, c.remote, got)
		}
	}
}

// The first password never comes from a program on the speaker, by whatever address it calls.
func TestFirstPasswordNotFromTheSpeaker(t *testing.T) {
	for _, c := range []struct {
		local, remote string
		self          bool
	}{
		{"127.0.0.1:80", "127.0.0.1:4000", true},
		{"[::1]:80", "[::1]:4000", true},
		{"10.0.0.3:80", "10.0.0.3:4000", true},
		{"10.0.0.3:80", "[::ffff:10.0.0.3]:4000", true},
		{"10.0.0.3:80", "10.0.0.9:4000", false},
		{"10.0.0.3:80", "kaputt", true},
	} {
		req := httptest.NewRequest("POST", "/api/first-password", nil)
		req.RemoteAddr = c.remote
		a, _ := net.ResolveTCPAddr("tcp", c.local)
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, net.Addr(a)))
		if got := fromSpeaker(req); got != c.self {
			t.Errorf("%s from %s: %v", c.local, c.remote, got)
		}
	}
	w, srv, _, _ := eraseWebServer(t)
	os.WriteFile(passwordOpenFile(w.app.cfg), nil, 0o600)
	w.login.setHash("")
	fromSpeaker = func(*http.Request) bool { return true }
	if code, _, _ := postJSON(t, srv, "/api/first-password", `{"password":"neu12345"}`, nil); code != 403 {
		t.Fatalf("from the speaker itself: %d", code)
	}
	fromSpeaker = func(*http.Request) bool { return false }
	for _, p := range []string{"/api/first-password", "/api/login"} {
		if code, _, _ := postJSON(t, srv, p, `{"password":"`+strings.Repeat("x", 5000)+`"}`, nil); code != 400 && code != 413 {
			t.Errorf("%s: 5 KB before signing in: %d", p, code)
		}
	}
}

// Die ganze Weboberfläche ist aus dem Einrichtungsnetz nicht erreichbar (auch über 443, das die Firewall dort für
// den Hersteller offen lässt).
func TestWebRefusedFromTheSetupNetwork(t *testing.T) {
	w, _, _, _ := eraseWebServer(t)
	h := w.routes()
	for _, c := range []struct {
		local, remote string
		code          int
	}{
		{"192.168.43.1:443", "192.168.43.7:5000", 403},
		{"10.0.0.3:443", "192.168.43.7:5000", 403},
		{"10.0.0.3:443", "10.0.0.9:5000", 401},
	} {
		req := httptest.NewRequest("GET", "/api/status", nil)
		req.RemoteAddr = c.remote
		a, _ := net.ResolveTCPAddr("tcp", c.local)
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, net.Addr(a)))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.code {
			t.Errorf("%s von %s: %d", c.local, c.remote, rec.Code)
		}
	}
}

// Nur unter einer Adresse oder einem eigenen Namen des Lautsprechers (gegen DNS-Rebinding).
func TestFirstPasswordNeedsTheSpeakersName(t *testing.T) {
	w, srv, _, _ := eraseWebServer(t)
	w.app.cfg.Set(map[string]string{"DHCP_HOSTNAME": "invoke"})
	os.WriteFile(passwordOpenFile(w.app.cfg), nil, 0o600)
	w.login.setHash("")
	w.app.first.allow("127.0.0.1", time.Now())
	w.app.first.takesPress("mic", time.Now())
	for _, c := range []struct {
		host string
		want int
	}{{"evil.example", 403}, {"invoke.evil.example", 403}, {"invoke.local", 200}} {
		code, b, _ := postJSON(t, srv, "/api/first-password", `{"password":"neu123"}`, func(r *http.Request) { r.Host = c.host })
		if code != c.want {
			t.Fatalf("%s: %d %s", c.host, code, b)
		}
	}
	for _, host := range []string{"127.0.0.1:8080", "[::1]:80", "10.0.0.3", "localhost", "INVOKE.lan", "invoke"} {
		if !speakerHost(&http.Request{Host: host}, w.app.cfg) {
			t.Errorf("%s abgelehnt", host)
		}
	}
}

// Ein unvollständiges Ergebnis steht im Status (nur angemeldet), bis es zur Kenntnis genommen ist (nur mit Sitzung).
func TestEraseResultShownUntilNoted(t *testing.T) {
	_, srv, full, _ := eraseWebServer(t)
	writePrivate(filepath.Join(dataDir, eraseResultName), []byte("incomplete\n3 tries could not remove everything\n"))
	c := sessionFor(t, srv)
	status := func() eraseResult {
		req, _ := http.NewRequest("GET", srv.URL+"/api/status", nil)
		req.AddCookie(c)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var st struct{ Erase eraseResult }
		json.NewDecoder(r.Body).Decode(&st)
		return st.Erase
	}
	if r := status(); r.Kind != resultIncomplete || !strings.Contains(r.Reason, "3 tries") {
		t.Fatalf("Status: %+v", r)
	}
	if code, _, _ := postJSON(t, srv, "/api/system/erase-result", `{}`, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+full) }); code != 403 {
		t.Fatalf("mit API-Schlüssel: %d", code)
	}
	if code, _, _ := postJSON(t, srv, "/api/system/erase-result", `{}`, func(r *http.Request) { r.AddCookie(c) }); code != 200 {
		t.Fatalf("zur Kenntnis genommen: %d", code)
	}
	if r := status(); r.Kind != "" {
		t.Fatalf("danach: %+v", r)
	}
	writePrivate(filepath.Join(dataDir, eraseResultName), []byte("done\n\n"))
	if r := status(); r.Kind != "" {
		t.Fatalf("vollständig gelöscht wird nicht gemeldet: %+v", r)
	}
}

// Eine offene Sitzung allein reicht nicht, um SSH einzuschalten, eine Sicherung einzuspielen oder das Passwort zu ändern.
func TestAccessChangesNeedThePassword(t *testing.T) {
	w, srv, full, _ := eraseWebServer(t)
	cfg := w.app.cfg
	cfg.Set(map[string]string{"SSH": "off"})
	c := sessionFor(t, srv)
	in := func(r *http.Request) { r.AddCookie(c) }
	if code, _, _ := postJSON(t, srv, "/api/ssh", `{"on":true,"password":"geheim1"}`, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+full) }); code != 403 || w.app.sshOn() {
		t.Fatalf("SSH mit API-Schlüssel: %d", code)
	}
	for _, x := range []struct {
		body string
		code int
		on   bool
	}{{`{"on":true}`, 400, false}, {`{"on":true,"password":"falsch"}`, 400, false}, {`{"on":true,"password":"geheim1"}`, 200, true}, {`{"on":false}`, 200, false}} {
		if code, b, _ := postJSON(t, srv, "/api/ssh", x.body, in); code != x.code || w.app.sshOn() != x.on {
			t.Fatalf("%s: %d %s, an %v", x.body, code, b, w.app.sshOn())
		}
	}
	if code, b, _ := postJSON(t, srv, "/api/restore", "x", in); code != 400 || !strings.Contains(b, "wrong password") {
		t.Fatalf("Sicherung ohne Passwort: %d %s", code, b)
	}
	if code, b, _ := postJSON(t, srv, "/api/restore", "x", func(r *http.Request) { in(r); r.Header.Set(confirmHeader, "geheim%31") }); code != 400 || strings.Contains(b, "wrong password") {
		t.Fatalf("Sicherung mit Passwort: %d %s", code, b)
	}
	put := func(body string) error {
		return w.putSettings("device", httptest.NewRequest("PUT", "/api/settings/device", strings.NewReader(body)))
	}
	if put(`{"webPassword":"neues1"}`) == nil || put(`{"webPassword":"neues1","currentPassword":"falsch"}`) == nil {
		t.Fatal("Passwort ohne das alte geändert")
	}
	if err := put(`{"webPassword":"neues1","currentPassword":"geheim1"}`); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(initialPasswordFile(cfg), []byte("x"), 0o600) // auch das erzeugte braucht Bestätigung: es kann lange gelten
	if put(`{"webPassword":"neues2"}`) == nil || put(`{"webPassword":"neues2","currentPassword":"neues1"}`) != nil {
		t.Fatal("erzeugtes Passwort: ohne Bestätigung geändert oder mit abgelehnt")
	}
}

// Das erste Passwort braucht einen Tastendruck am Lautsprecher.
func TestFirstPasswordNeedsAPress(t *testing.T) {
	w, srv, _, _ := eraseWebServer(t)
	os.WriteFile(passwordOpenFile(w.app.cfg), nil, 0o600)
	w.login.setHash("")
	// erst eine Taste am Lautsprecher: Reset und Drehrad zählen nicht, ein anderes Gerät kommt nicht dazwischen
	set := func() int { c, _, _ := postJSON(t, srv, "/api/first-password", `{"password":"neu123"}`, nil); return c }
	w.app.first.takesPress("mic", time.Now()) // niemand wartet: gilt nicht für später
	if c := set(); c != 428 {
		t.Fatalf("ohne Tastendruck: %d", c)
	}
	w.app.onButton("reset", "short")
	w.app.onButton("volumeup", "short")
	if c := set(); c != 428 {
		t.Fatalf("Reset oder Drehrad zählte: %d", c)
	}
	if w.app.first.waiting(time.Now().Add(2 * firstPressWait)) {
		t.Fatal("wartet ewig")
	}
	// ein zweites Gerät dazwischen: der Druck gilt keinem von beiden
	if err := w.app.first.allow("192.0.2.9", time.Now()); err != errTwoDevices {
		t.Fatalf("zweites Gerät: %v", err)
	}
	if w.app.first.takesPress("mic", time.Now()) || set() == 200 || w.app.first.allow("192.0.2.9", time.Now()) == nil {
		t.Fatal("der Druck galt trotz zweier Geräte")
	}
	// wer dauernd fragt, bekommt den Platz auch nach Ablauf der Minute nicht
	for at := time.Duration(0); at < 5*firstPressWait; at += firstPressWait / 4 {
		if err := w.app.first.allow([]string{"127.0.0.1", "192.0.2.9"}[int(at/(firstPressWait/4))%2], time.Now().Add(at)); err != errTwoDevices {
			t.Fatalf("nach %s: %v", at, err)
		}
	}
	w.app.first.done()
	set()
	w.app.onButton("mic", "short")
	if c := set(); c != 200 {
		t.Fatalf("nach dem Tastendruck: %d", c)
	}
}

// Falsches Passwort zu einer großen Sicherung: die Antwort kommt an, statt dass die Verbindung reißt.
func TestRestoreWrongPasswordLargeBackup(t *testing.T) {
	_, srv, _, _ := eraseWebServer(t)
	c := sessionFor(t, srv)
	for range 4 {
		if code, b, _ := postJSON(t, srv, "/api/restore", strings.Repeat("x", 5<<20), func(r *http.Request) { r.AddCookie(c) }); code != 400 || !strings.Contains(b, "wrong password") {
			t.Fatalf("%d %s", code, b)
		}
	}
}
