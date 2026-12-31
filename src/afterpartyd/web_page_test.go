package main

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"afterparty/esphomeapi"
)

func freePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	return port
}

func newTestPage(ta *testApp, port string) (p *webPage, announced *int) {
	announced = new(int)
	p = newWebPage(ta.app, &webServer{app: ta.app, login: newLoginState(""), tokens: loadTokens(filepath.Join(filepath.Dir(ta.cfg.path), "tokens.json"))}, "127.0.0.1:"+port)
	p.announce = func(port int, _ bool) func() { *announced = port; return func() { *announced = 0 } }
	ta.page = p
	return p, announced
}

// Schalter "Web page" in Home Assistant: schaltet die Weboberfläche ohne Neustart ein und aus, merkt es sich in der config
// und weckt den Hook für die Firewall; Home Assistant bleibt verbunden.
func TestWebPageSwitchInHomeAssistant(t *testing.T) {
	start, _ := newSpeaker(t)
	s := start()
	ta := &testApp{app: s.a}
	ta.cfg.Set(map[string]string{"WEB_UI": "off"})
	woke := 0
	ta.wakeHook = func() { woke++ }
	port := freePort(t)
	p, announced := newTestPage(ta, port)
	h, _ := storePassword(ta.cfg, "eigenes-1") // nicht das erste Mal: kein Tastendruck
	p.base.login.setHash(h)
	t.Cleanup(func() { p.Set(false) })
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	up := func() bool {
		r, err := (&http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Get("http://127.0.0.1:" + port + "/")
		if err == nil {
			r.Body.Close()
		}
		return err == nil
	}
	if up() || *announced != 0 {
		t.Fatal("WEB_UI=off: Seite erreichbar")
	}
	s.stop() // wie beim Hochfahren: die Seite steht vor der ESPHome-API fest
	s = start()
	c := pairedESPHome(t, s)
	key := esphomeKey("web_page")
	c.Send(&esphomeapi.SubscribeStatesRequest{})
	for i, on := range []bool{true, false, true} {
		c.Send(&esphomeapi.SwitchCommandRequest{Key: key, State: on})
		var sw esphomeapi.SwitchStateResponse
		for sw.Key != key || sw.State != on {
			sw = esphomeapi.SwitchStateResponse{}
			esphomeapi.Unmarshal(expectMsg(t, c, 26), &sw)
		}
		if up() != on || webUIOff(ta.cfg) == on || (*announced != 0) != on || woke != i+1 {
			t.Fatalf("Schalter %v: erreichbar %v, config %q, angekündigt %d, Hook %d", on, up(), ta.cfg.Get("WEB_UI", ""), *announced, woke)
		}
	}
}

// pairedESPHome: in Home Assistant hinzugefügt und mit dem neuen Schlüssel verbunden.
func pairedESPHome(t *testing.T, s *esphomeSvc) *esphomeapi.Client {
	t.Helper()
	key := bytes.Repeat([]byte{7}, 32)
	add := dialESPHome(t, s, make([]byte, 32))
	add.Send(&esphomeapi.NoiseEncryptionSetKeyRequest{Key: []byte(base64.StdEncoding.EncodeToString(key))})
	expectMsg(t, add, 125)
	return dialESPHome(t, s, key)
}

func passwordPage(t *testing.T) (s *esphomeSvc, p *webPage, shown func() string, valid func(string) bool) {
	t.Helper()
	start, _ := newSpeaker(t)
	s = start()
	ta := &testApp{app: s.a}
	ta.cfg.Set(map[string]string{"WEB_UI": "off"})
	os.WriteFile(passwordOpenFile(ta.cfg), nil, 0o600) // nach "Alle Einstellungen löschen": noch keines
	ta.wakeHook = func() {}
	p, _ = newTestPage(ta, freePort(t))
	t.Cleanup(func() { p.Set(false) })
	shown = func() string {
		m := s.webPasswordState().(*esphomeapi.TextSensorStateResponse)
		if m.MissingState != (m.State == "") {
			t.Fatalf("%+v", m)
		}
		return m.State
	}
	valid = func(pw string) bool { return pw != "" && verifyPassword(pw, p.base.login.currentHash()) }
	return s, p, shown, valid
}

// Das Passwort der Seite steht in Home Assistant, solange sie an ist und das erzeugte Passwort gilt; ein Knopf erzeugt ein
// neues und meldet alle ab. Ein eigenes zeigt der Lautsprecher nie (er kennt nur den Hash).
func TestWebPagePasswordInHomeAssistant(t *testing.T) {
	s, p, shown, valid := passwordPage(t)
	if shown() != "" {
		t.Fatal("Passwort bei ausgeschalteter Seite")
	}
	pairedESPHome(t, s)
	if !waitFor(func() bool { return !p.On() }) {
		t.Fatal("hinzugefügt: Seite noch an")
	}
	p.Set(true)
	first := shown()
	if !valid(first) || passwordOpen(s.a.cfg) {
		t.Fatalf("eingeschaltet: %q gilt nicht, oder jeder im Netz kann noch das erste setzen", first)
	}
	p.Set(false)
	p.Set(true)
	if shown() != first {
		t.Fatal("jedes Einschalten ändert das Passwort")
	}
	p.base.login.sessions["x"] = time.Now().Add(time.Hour)
	ha := dialESPHome(t, s, s.key) // switching the page made Home Assistant reconnect
	ha.Send(&esphomeapi.ButtonCommandRequest{Key: esphomeKey("web_page_new_password")})
	if !waitFor(func() bool { return shown() != first }) || !valid(shown()) || valid(first) || len(p.base.login.sessions) != 0 {
		t.Fatal("Knopf: kein neues gültiges Passwort, oder noch jemand angemeldet")
	}
}

// Ein eigenes Passwort zeigt und ersetzt Home Assistant nie: Wer einen Lautsprecher zuerst hinzufügt, bekommt damit nicht
// die Weboberfläche des Besitzers.
func TestWebPageKeepsOwnPassword(t *testing.T) {
	s, p, shown, valid := passwordPage(t)
	h, _ := storePassword(s.a.cfg, "eigenes-1")
	p.base.login.setHash(h)
	p.Set(true)
	s.button(esphomeKey("web_page_new_password"))
	if shown() != "" || !valid("eigenes-1") {
		t.Fatal("eigenes Passwort gezeigt oder ersetzt")
	}
	for _, e := range s.entities() {
		if b, ok := e.info.(*esphomeapi.ListEntitiesButtonResponse); ok && b.ObjectID == "web_page_new_password" {
			t.Fatal("Knopf ohne Wirkung angeboten")
		}
	}
}

// Whoever adds the speaker (again) must not find a password that Home Assistant showed before: page off, password void, and
// the next time needs a press on the speaker. A password the owner set stays.
func TestWebPageGeneratedPasswordEndsWithANewKey(t *testing.T) {
	s, p, shown, valid := passwordPage(t)
	p.Set(true)
	old := shown()
	if err := s.saveKey(nil); err != nil || !valid(old) {
		t.Fatalf("removed: %v", err)
	}
	if err := s.saveKey(bytes.Repeat([]byte{7}, 32)); err != nil {
		t.Fatal(err)
	}
	if shown() != "" || valid(old) || p.base.login.currentHash() != "" || s.a.cfg.Get("WEB_PASSWORD_HASH", "") != "" {
		t.Fatal("the old generated password is still there")
	}
	if !waitFor(func() bool { return !p.On() }) {
		t.Fatal("page still on")
	}
	if p.Switch(true); p.On() || !p.needsPress() {
		t.Fatal("on again without a press on the speaker")
	}
	h, _ := storePassword(s.a.cfg, "eigenes-1")
	p.base.login.setHash(h)
	p.Set(true)
	s.saveKey(nil)
	if s.saveKey(bytes.Repeat([]byte{8}, 32)); !valid("eigenes-1") || !p.On() {
		t.Fatal("the owner's own password must stay")
	}
}

// Mit HTTPS: Ausschalten schließt beide Ports und auch offene Verbindungen.
func TestWebPageOffClosesOpenConnections(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	oldDir := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = oldDir })
	port, tlsPort := freePort(t), freePort(t)
	ta.cfg.Set(map[string]string{"WEB_TLS": "on", "WEB_TLS_PORT": tlsPort})
	p, announced := newTestPage(ta, port)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	for _, port := range []string{port, tlsPort} {
		c, err := tls.Dial("tcp", "127.0.0.1:"+port, &tls.Config{InsecureSkipVerify: true})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		defer func() {
			c.SetReadDeadline(time.Now().Add(3 * time.Second))
			if _, err := c.Read(make([]byte, 1)); err == nil {
				t.Error("Antwort nach dem Ausschalten")
			} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
				t.Errorf("Port %s: Verbindung noch offen", port)
			}
			if c, err := net.Dial("tcp", "127.0.0.1:"+port); err == nil {
				c.Close()
				t.Errorf("Port %s noch offen", port)
			}
		}()
	}
	if want := tlsPort; *announced == 0 {
		t.Fatalf("nicht angekündigt (%s)", want)
	}
	if err := p.Set(false); err != nil {
		t.Fatal(err)
	}
}

// Das erste Einschalten braucht einen Tastendruck am Lautsprecher: Auf einem frisch installierten gibt es kein Passwort des
// Besitzers, und hinzufügen darf ihn, wer im Netz zuerst kommt. Danach reicht der Schalter.
func TestWebPageFirstTimeNeedsPress(t *testing.T) {
	start, _ := newSpeaker(t)
	s := start()
	s.a.cfg.Set(map[string]string{"WEB_UI": "off"})
	if ensurePassword(s.a.cfg) != "" {
		t.Fatal("Passwort erzeugt, obwohl die Seite aus ist: der Tastendruck entfiele")
	}
	p, _ := newTestPage(&testApp{app: s.a}, freePort(t))
	t.Cleanup(func() { p.Set(false) })
	turn := func(on bool) {
		s.switchCommand(&esphomeapi.SwitchCommandRequest{Key: esphomeKey("web_page"), State: on})
	}
	hint := func() string { return s.webPasswordState().(*esphomeapi.TextSensorStateResponse).State }
	var fr ringFrame

	s.a.onButton("mute", "short")
	s.button(esphomeKey("web_page_new_password"))
	if turn(true); p.On() || p.base.login.currentHash() != "" || hint() != pageNeedsPress || !s.a.setupScene(time.Now(), &fr) {
		t.Fatalf("ohne Tastendruck: an %v, Hinweis %q", p.On(), hint())
	}
	if s.a.onButton("volume", "up"); !p.needsPress() {
		t.Fatal("Drehrad gibt frei")
	}
	turn(false)
	s.a.onButton("mute", "short") // ausgeschaltet: gibt nichts mehr frei
	turn(true)
	p.pressBy = time.Now().Add(-time.Second) // abgelaufen: ebenso
	s.a.onButton("mute", "short")
	if time.Sleep(50 * time.Millisecond); p.On() || hint() != "" {
		t.Fatal("ausgeschaltet oder abgelaufen, trotzdem freigegeben")
	}
	turn(true)
	s.a.onButton("mute", "short")
	if !waitFor(p.On) || hint() == "" || hint() == pageNeedsPress || s.a.setupScene(time.Now(), &fr) {
		t.Fatalf("nach dem Tastendruck: an %v, Hinweis %q", p.On(), hint())
	}
	turn(false)
	if turn(true); !p.On() {
		t.Fatal("beim zweiten Mal wieder ein Tastendruck")
	}
}

// A status request (an open web page asks all the time) while Home Assistant's key is being saved: neither waits for the other.
func TestStatusWhileTheKeyIsSaved(t *testing.T) {
	start, _ := newSpeaker(t)
	s := start()
	saving, asked := make(chan struct{}), make(chan struct{})
	s.srv.SaveKey = func(key []byte) error { // the server holds its lock here
		close(saving)
		time.Sleep(100 * time.Millisecond) // by now the request below waits for that lock
		return s.saveKey(key)
	}
	go func() {
		<-saving
		s.Status()
		close(asked)
	}()
	dialESPHome(t, s, make([]byte, 32)).Send(&esphomeapi.NoiseEncryptionSetKeyRequest{Key: []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))})
	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("both wait for each other")
	}
}
