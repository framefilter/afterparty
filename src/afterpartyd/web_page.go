package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"afterparty/esphomeapi"
)

// webPage: die Weboberfläche als Ganzes, zur Laufzeit ein- und ausschaltbar (Schalter "Web page" in Home Assistant).
// Gemerkt wird es als WEB_UI in der config; die Firewall richtet sich danach (hook.sh).
type webPage struct {
	a        *app
	base     *webServer
	addr     string
	announce func(port int, tlsOn bool) func()

	mu      sync.Mutex
	stop    func()    // nil: aus
	reann   func()    // Ankündigung im Netz erneuern
	pressBy time.Time // bis dahin schaltet ein Tastendruck die Seite zum ersten Mal ein
}

func newWebPage(a *app, base *webServer, addr string) *webPage {
	p := &webPage{a: a, base: base, addr: addr}
	p.announce = func(port int, tlsOn bool) func() { return a.peers.Announce(port, tlsOn) }
	a.haAdded = p.closeOpen
	return p
}

// Start: beim Hochfahren, nach der config.
func (p *webPage) Start() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if webUIOff(p.a.cfg) {
		logf("Web interface off (WEB_UI=\"off\"): no web port")
		return nil
	}
	return p.open()
}

// Reannounce: neuer Name des Lautsprechers.
func (p *webPage) Reannounce() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stop != nil && p.reann != nil {
		p.reann()
	}
}

func (p *webPage) On() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stop != nil
}

// Set schaltet um. Ausschalten trennt auch offene Verbindungen; der Rest von afterpartyd merkt davon nichts.
func (p *webPage) Set(on bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if on == (p.stop != nil) {
		return nil
	}
	v := "off"
	if on {
		v = "on"
	}
	if err := p.a.cfg.Set(map[string]string{"WEB_UI": v}); err != nil {
		return err
	}
	if on {
		if p.base.login.currentHash() == "" { // nie das erste Passwort dem überlassen, der die Seite zuerst öffnet
			p.newPasswordLocked()
		}
		if err := p.open(); err != nil {
			return errors.Join(err, p.a.cfg.Set(map[string]string{"WEB_UI": "off"}))
		}
	} else {
		p.stop()
		p.stop = nil
		logf("Web interface off")
	}
	p.a.wake() // Port in der Firewall gleich öffnen oder schließen
	return nil
}

// pageNeedsPress steht in Home Assistant statt des Passworts, solange der Lautsprecher auf den Tastendruck wartet.
const pageNeedsPress = "Press a button on the speaker"

// Switch: der Schalter in Home Assistant. Solange es noch kein Passwort gibt (nie eingeschaltet), braucht das Einschalten
// eine Minute lang einen Tastendruck am Lautsprecher; der Ring funkelt so lange (improv_auth.go: setupScene).
func (p *webPage) Switch(on bool) error {
	p.mu.Lock()
	first := on && p.stop == nil && p.base.login.currentHash() == ""
	p.pressBy = time.Time{}
	if first {
		p.pressBy = time.Now().Add(time.Minute)
		time.AfterFunc(time.Minute+time.Second, func() { p.a.emit("settings", nil) }) // Hinweis wieder weg
	}
	p.mu.Unlock()
	if first {
		logf("Web interface: waiting for a button press on the speaker (first time)")
		return nil
	}
	return p.Set(on)
}

func (p *webPage) needsPress() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Now().Before(p.pressBy)
}

// takesPress: der Druck schaltet die Seite ein und soll nichts anderes auslösen.
func (p *webPage) takesPress(name string) bool {
	if p == nil || !setupButton(name) || !p.needsPress() {
		return false
	}
	p.mu.Lock()
	p.pressBy = time.Time{}
	p.mu.Unlock()
	go func() {
		logErr("Web interface", p.Set(true))
		p.a.emit("settings", nil)
	}()
	return true
}

// closeOpen: der Lautsprecher kam nach Home Assistant, bevor jemand ein Passwort für die Seite gesetzt hat. Sie geht aus,
// statt dem Ersten zu gehören, der sie öffnet; Home Assistant schaltet sie mit einem erzeugten Passwort wieder ein.
// A generated password goes as well: Home Assistant shows it, and whoever adds the speaker first (also one that was removed
// from its Home Assistant before) could read it. Switching the page on then needs a press on the speaker again.
func (p *webPage) closeOpen() {
	generated := generatedPasswordActive(p.a.cfg)
	if !passwordOpen(p.a.cfg) && !generated {
		return
	}
	if generated {
		firstPasswordMu.Lock()
		p.a.cfg.Delete("WEB_PASSWORD_HASH")
		p.base.login.setHash("")
		os.Remove(initialPasswordFile(p.a.cfg))
		firstPasswordMu.Unlock()
		logf("Web interface: the speaker was added, its generated password is no longer valid")
	}
	go func() { logErr("Web interface", p.Set(false)) }() // the caller holds the lock of the Home Assistant connection
}

// ownPassword: der Besitzer hat selbst eines gesetzt.
func (p *webPage) ownPassword() bool {
	return p.base.login.currentHash() != "" && !generatedPasswordActive(p.a.cfg)
}

// NewPassword erzeugt ein neues Passwort und meldet alle ab. Ein eigenes ersetzt es nie: Hinzufügen darf den Lautsprecher,
// wer im Netz zuerst kommt, und die Weboberfläche kann mehr als Home Assistant (SSH-Schlüssel, Updates).
func (p *webPage) NewPassword() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ownPassword() {
		logf("Web interface: the owner set a password, no new one from Home Assistant")
		return
	}
	if p.base.login.currentHash() == "" {
		logf("Web interface: no new password before it was switched on once")
		return
	}
	p.newPasswordLocked()
}

func (p *webPage) newPasswordLocked() {
	firstPasswordMu.Lock()
	defer firstPasswordMu.Unlock()
	p.base.login.setHash(generatePassword(p.a.cfg))
	os.Remove(passwordOpenFile(p.a.cfg))
}

// Password: das erzeugte Passwort, solange die Seite an ist und es gilt.
func (p *webPage) Password() string {
	if !p.On() {
		return ""
	}
	b, _ := os.ReadFile(initialPasswordFile(p.a.cfg))
	return strings.TrimSpace(string(b))
}

func (p *webPage) open() error {
	https, err := newHTTPS(p.a.cfg, dataDir)
	if err != nil {
		logf("HTTPS: %v - continuing with HTTP only", err)
	}
	p.base.login.secure = https != nil
	w := &webServer{app: p.base.app, login: p.base.login, tokens: p.base.tokens, https: https}
	stop, err := w.serve(p.addr)
	if err != nil {
		return err
	}
	unannounce := p.announce(announcePort(p.a.cfg, p.addr, https != nil), https != nil)
	p.reann = func() {
		unannounce()
		unannounce = p.announce(announcePort(p.a.cfg, p.addr, https != nil), https != nil)
	}
	p.stop = func() { unannounce(); stop() }
	return nil
}

// serve startet die Weboberfläche und liefert, was sie beendet; mit WEB_TLS="on" oder "acme" zusätzlich HTTPS (HTTP
// leitet dann um).
func (w *webServer) serve(addr string) (stop func(), err error) {
	h := w.routes()
	conns := newConnTracker(webConnsPerIP, webConnsMax, preAuthIdle) // alle Ports zusammen
	srv := newWebHTTPServer(h, conns)
	if w.https == nil {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return nil, err
		}
		logf("Web interface on %s", addr)
		go func() { served(srv.Serve(conns.listen(ln))) }()
		return func() { srv.Close(); conns.closeAll() }, nil
	}
	port := w.app.cfg.Get("WEB_TLS_PORT", "443")
	srv.TLSConfig, srv.ErrorLog = w.https.TLSConfig(), tlsErrorLog()
	host, _, _ := net.SplitHostPort(addr)
	ln, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.https.Start(ctx)
	plain := w.servePlain(addr, h, conns)
	logf("Web interface on :%s (HTTPS, %s)", port, map[string]string{"on": "self-signed certificate", "acme": "Let's Encrypt"}[w.https.mode])
	go func() { served(srv.ServeTLS(conns.listen(ln), "", "")) }()
	return func() { cancel(); plain(); srv.Close(); conns.closeAll() }, nil
}

// servePlain: HTTP-Port neben HTTPS: TLS dort direkt, sonst Umleitung auf HTTPS an demselben Port (tls_sniff.go). Ist
// er belegt, bleibt HTTPS allein.
func (w *webServer) servePlain(addr string, h http.Handler, conns *connTracker) (stop func()) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Print(err)
		return func() {}
	}
	logf("HTTP on %s: HTTPS on the same port, plain HTTP redirects to it", addr)
	ln = conns.listen(ln)
	go serveSniffed(ln, h, w.https.TLSConfig(), []string{hostName(w.app.cfg), "localhost"}, sniffTimeout)
	return func() { ln.Close() }
}

// served: ein Server, der nicht abgeschaltet wurde, darf nicht enden (der Hook startet afterpartyd dann neu).
func served(err error) {
	if !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
		log.Fatal(err)
	}
}

func (s *esphomeSvc) webPageEntities() []espEntity {
	key := esphomeKey("web_page")
	out := []espEntity{{info: &esphomeapi.ListEntitiesSwitchResponse{ObjectID: "web_page", Key: key, Name: "Web page",
		Icon: "mdi:web", EntityCategory: esphomeapi.CategoryConfig},
		state: func() esphomeapi.Message { return &esphomeapi.SwitchStateResponse{Key: key, State: s.a.page.On()} }},
		{info: &esphomeapi.ListEntitiesTextSensorResponse{ObjectID: "web_page_password", Key: esphomeKey("web_page_password"),
			Name: "Web page password", Icon: "mdi:form-textbox-password", EntityCategory: esphomeapi.CategoryDiagnostic}, state: s.webPasswordState},
	}
	if !s.a.page.ownPassword() {
		out = append(out, espEntity{info: &esphomeapi.ListEntitiesButtonResponse{ObjectID: "web_page_new_password",
			Key: esphomeKey("web_page_new_password"), Name: "New web page password", Icon: "mdi:lock-reset",
			EntityCategory: esphomeapi.CategoryConfig}})
	}
	return out
}

func (s *esphomeSvc) webPasswordState() esphomeapi.Message {
	pw := s.a.page.Password()
	if s.a.page.needsPress() {
		pw = pageNeedsPress
	}
	return &esphomeapi.TextSensorStateResponse{Key: esphomeKey("web_page_password"), State: pw, MissingState: pw == ""}
}
