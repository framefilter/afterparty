package main

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Passwort-Ablage: "pbkdf2-sha256:<Runden>:<Salz hex>:<Hash hex>" in WEB_PASSWORD_HASH (nur Hex und ":",
// damit die Shell-Konfiguration es unverändert einliest). Das Klartext-Passwort wird nirgends gespeichert.
const (
	pbkdfRounds = 60000
	sessionName = "afterparty_session"
	// Name vor der Umbenennung (Dezember 2026): gilt weiter, bis die letzte Sitzung von davor abgelaufen ist
	// (sessionLife nach dem 22.12.2026); im ersten Release danach entfällt er
	legacySessionName = "leuchtfeuer_session"
	sessionLife       = 30 * 24 * time.Hour
	minPassLen        = 6
	maxFailures       = 5
	lockDuration      = time.Minute
)

func pbkdf2SHA256(pw, salt []byte, rounds, n int) []byte {
	prf := hmac.New(sha256.New, pw)
	var out []byte
	for block := 1; len(out) < n; block++ {
		prf.Reset()
		prf.Write(salt)
		prf.Write([]byte{byte(block >> 24), byte(block >> 16), byte(block >> 8), byte(block)})
		u := prf.Sum(nil)
		t := append([]byte(nil), u...)
		for i := 1; i < rounds; i++ {
			prf.Reset()
			prf.Write(u)
			u = prf.Sum(u[:0])
			for j := range t {
				t[j] ^= u[j]
			}
		}
		out = append(out, t...)
	}
	return out[:n]
}

func hashPassword(pw string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	return fmt.Sprintf("pbkdf2-sha256:%d:%s:%s", pbkdfRounds, hex.EncodeToString(salt),
		hex.EncodeToString(pbkdf2SHA256([]byte(pw), salt, pbkdfRounds, 32)))
}

func verifyPassword(pw, stored string) bool {
	p := strings.Split(stored, ":")
	if len(p) != 4 || p[0] != "pbkdf2-sha256" {
		return false
	}
	rounds, err := strconv.Atoi(p[1])
	if err != nil || rounds < 1 || rounds > 5000000 {
		return false
	}
	salt, err1 := hex.DecodeString(p[2])
	want, err2 := hex.DecodeString(p[3])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare(pbkdf2SHA256([]byte(pw), salt, rounds, len(want)), want) == 1
}

func checkNewPassword(pw string) error {
	if len([]rune(pw)) < minPassLen {
		return uiErrorf("password: at least %d characters", "Passwort: mindestens %d Zeichen", minPassLen)
	}
	return nil
}

// storePassword hasht und schreibt WEB_PASSWORD_HASH; ein altes Klartext-Passwort wird entfernt.
func storePassword(cfg *shellConfig, pw string) (string, error) {
	h := hashPassword(pw)
	if err := cfg.Set(map[string]string{"WEB_PASSWORD_HASH": h}); err != nil {
		return "", err
	}
	os.Remove(initialPasswordFile(cfg)) // ein eigenes Passwort ersetzt das erzeugte
	return h, cfg.Delete("WEB_PASSWORD")
}

// initialPasswordFile: das beim ersten Start erzeugte Passwort, nur für root lesbar, neben der config. Nie im
// Protokoll (das gehen Diagnosepaket und Syslog weiter); gelöscht, sobald ein eigenes Passwort gesetzt wird.
func initialPasswordFile(cfg *shellConfig) string {
	return filepath.Join(filepath.Dir(cfg.path), "initial-password")
}

// passwordOpenFile: Merker nach "Alle Einstellungen löschen" (erase_run.go): kein Passwort, die Anmeldeseite lässt
// das erste setzen (erase_web.go), statt dass afterpartyd eines erzeugt, das nur root lesen kann.
func passwordOpenFile(cfg *shellConfig) string {
	return filepath.Join(filepath.Dir(cfg.path), passwordOpenName)
}

func passwordOpen(cfg *shellConfig) bool {
	_, err := os.Stat(passwordOpenFile(cfg))
	return err == nil
}

// generatedPasswordActive: gilt noch das erzeugte Passwort? (Hinweis in der Oberfläche)
func generatedPasswordActive(cfg *shellConfig) bool {
	_, err := os.Stat(initialPasswordFile(cfg))
	return err == nil
}

// ensurePassword: Hash des Web-Passworts; Altbestand im Klartext wird einmalig gehasht, ohne Passwort wird eines
// erzeugt und in initialPasswordFile abgelegt.
func ensurePassword(cfg *shellConfig) string {
	hash := cfg.Get("WEB_PASSWORD_HASH", "")
	if plain := cfg.Get("WEB_PASSWORD", ""); plain != "" { // Altbestand: Klartext einmalig in einen Hash umwandeln
		if hash == "" && checkNewPassword(plain) == nil {
			hash, _ = storePassword(cfg, plain)
		} else {
			cfg.Delete("WEB_PASSWORD")
		}
	}
	if hash != "" {
		return hash
	}
	if passwordOpen(cfg) {
		logf("Web interface: no password after \"%s\", the sign-in page asks for a new one", eraseLabelEn)
		return ""
	}
	if webUIOff(cfg) {
		return "" // entsteht beim ersten Einschalten, nach einem Tastendruck (web_page.go: Switch)
	}
	return generatePassword(cfg)
}

// generatePassword setzt ein zufälliges Passwort und legt es in initialPasswordFile ab.
func generatePassword(cfg *shellConfig) string {
	pw := randomPassword()
	hash, err := storePassword(cfg, pw)
	if err != nil {
		logf("Saving password: %v", err)
	}
	f := initialPasswordFile(cfg)
	os.Remove(f)
	if err := os.WriteFile(f, []byte(pw+"\n"), 0o600); err != nil {
		logf("ERROR: Web interface: generated password could not be saved (%v) - set one with scripts/set-web-password.sh", err)
		return hash
	}
	logf("Web interface: no password set, generated one, readable only by root in %s (change it in Settings)", f)
	return hash
}

// setPasswordFromStdin: `afterpartyd -set-password` liest das Passwort aus der ersten Zeile von stdin (nie aus der Kommandozeile).
func setPasswordFromStdin(cfgPath string) error {
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return fmt.Errorf("kein Passwort auf stdin")
	}
	pw := strings.TrimRight(line, "\r\n")
	if err := checkNewPassword(pw); err != nil {
		return err
	}
	_, err = storePassword(&shellConfig{path: cfgPath}, pw)
	return err
}

// ---- Anmeldung mit Sitzung ----

// Sitzungen: im Speicher und (nur als SHA-256 des Schlüssels) in /data/afterparty/sessions.json, damit ein Neustart von
// afterpartyd niemanden abmeldet. Abgelaufene Sitzungen und alte Fehlversuche räumt ein Hintergrundlauf alle 10 Minuten weg.
type loginState struct {
	mu       sync.Mutex
	hash     string
	sessions map[string]time.Time // SHA-256 (hex) des Sitzungsschlüssels -> Ablauf
	fails    map[string]*failure
	path     string                     // Ablage der Sitzungen ("" = nicht speichern)
	secure   bool                       // nur über HTTPS: Cookie mit Secure
	verify   func(pw, hash string) bool // nil: verifyPassword (Tests setzen eine schnelle Prüfung)
}

type failure struct {
	n     int
	until time.Time
	last  time.Time
}

func newLoginState(hash string) *loginState {
	return &loginState{hash: hash, sessions: map[string]time.Time{}, fails: map[string]*failure{}}
}

func tokenKey(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// sessionFile: Ablage der Sitzungen, gebunden an den Passwort-Hash, mit dem sie entstanden. Ein Passwort, das außerhalb
// der Oberfläche gesetzt wird (scripts/set-web-password.sh), beendet sie so beim nächsten Start.
type sessionFile struct {
	Bind     string               `json:"bind"`
	Sessions map[string]time.Time `json:"sessions"`
}

// bindTag: Kennung des Passwort-Hashes (nicht der Hash selbst). Bis Release 5 mit dem früheren Namen gebildet;
// Release 6 schrieb sie mit diesem Salz neu, seitdem gilt nur noch dieses.
const bindSalt = "afterparty-sessions\x00"

func (l *loginState) bindTag() string {
	h := sha256.Sum256([]byte(bindSalt + l.hash))
	return hex.EncodeToString(h[:16])
}

// load liest gespeicherte Sitzungen (nur noch gültige und nur zum aktuellen Passwort).
func (l *loginState) load(path string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.path = path
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var f sessionFile
	if json.Unmarshal(b, &f) != nil || f.Bind != l.bindTag() {
		l.saveLocked() // andere oder ältere Ablage: verworfen
		return
	}
	for k, exp := range f.Sessions {
		if time.Now().Before(exp) && len(k) == 64 {
			l.sessions[k] = exp
		}
	}
}

// saveLocked schreibt die Sitzungen atomar (l.mu gehalten).
func (l *loginState) saveLocked() {
	if l.path == "" {
		return
	}
	b, _ := json.Marshal(sessionFile{Bind: l.bindTag(), Sessions: l.sessions})
	writePrivate(l.path, b)
}

// cleanup entfernt abgelaufene Sitzungen und Fehlversuche, die älter als 10 Minuten sind.
func (l *loginState) cleanup() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now, changed := time.Now(), false
	for k, exp := range l.sessions {
		if now.After(exp) {
			delete(l.sessions, k)
			changed = true
		}
	}
	for ip, f := range l.fails {
		if now.After(f.until) && now.Sub(f.last) > 10*time.Minute {
			delete(l.fails, ip)
		}
	}
	if changed {
		l.saveLocked()
	}
}

func (l *loginState) janitor() {
	for range time.Tick(10 * time.Minute) {
		l.cleanup()
	}
}

func (l *loginState) setHash(h string) {
	l.mu.Lock()
	l.hash = h
	l.sessions = map[string]time.Time{} // alle Sitzungen beenden
	l.saveLocked()
	l.mu.Unlock()
}

// sessionCookie: das Sitzungs-Cookie, sonst das unter dem alten Namen
func sessionCookie(r *http.Request) (*http.Cookie, error) {
	c, err := r.Cookie(sessionName)
	if err != nil {
		c, err = r.Cookie(legacySessionName)
	}
	return c, err
}

func (l *loginState) valid(r *http.Request) bool {
	c, err := sessionCookie(r)
	if err != nil {
		return false
	}
	k := tokenKey(c.Value)
	l.mu.Lock()
	defer l.mu.Unlock()
	exp, ok := l.sessions[k]
	if ok && time.Now().After(exp) {
		delete(l.sessions, k)
		return false
	}
	return ok
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func (l *loginState) login(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(rw, "POST required", http.StatusMethodNotAllowed)
		return
	}
	var v struct {
		Password string `json:"password"`
	}
	if err := decodeMax(r, &v, maxSignIn); err != nil {
		fail(rw, 400, err)
		return
	}
	f, hash, wait, strict := l.admit(clientIP(r))
	if f == nil {
		fail(rw, http.StatusTooManyRequests, uiErrorf("too many attempts, wait %d s", "zu viele Versuche, bitte %d s warten", wait))
		return
	}
	if strict { // Liste voller Sperren: strengere Bremse, Warteschlange begrenzt (login_limits.go)
		d, ok := strictBrake.reserve(nowFn(), strictAhead)
		if !ok {
			rw.Header().Set("Retry-After", strconv.Itoa(int(strictBrake.interval.Seconds())))
			fail(rw, http.StatusTooManyRequests, uiErrorf("too many attempts, wait %d s", "zu viele Versuche, bitte %d s warten",
				int(strictBrake.interval.Seconds())))
			return
		}
		sleepFn(d)
	}
	ok, busy := l.check(v.Password, hash)
	if busy {
		l.uncount(f)
		rw.Header().Set("Retry-After", "5")
		fail(rw, http.StatusTooManyRequests, uiErrorf("too many attempts, wait %d s", "zu viele Versuche, bitte %d s warten", 5))
		return
	}
	if !ok {
		time.Sleep(failDelay)
		fail(rw, http.StatusUnauthorized, uiErrorf("wrong password", "falsches Passwort"))
		return
	}
	l.startSession(rw, f)
	writeJSON(rw, map[string]bool{"ok": true})
}

// startSession: neue Sitzung samt Cookie; f: der vorab gezählte Anmeldeversuch (nil: keiner).
func (l *loginState) startSession(rw http.ResponseWriter, f *failure) {
	tok := make([]byte, 32)
	rand.Read(tok)
	t := hex.EncodeToString(tok)
	l.mu.Lock()
	if f != nil {
		l.passedLocked(f)
	}
	l.sessions[tokenKey(t)] = time.Now().Add(sessionLife)
	for k, exp := range l.sessions { // abgelaufene aufräumen
		if time.Now().After(exp) {
			delete(l.sessions, k)
		}
	}
	l.trimSessionsLocked()
	l.saveLocked()
	secure := l.secure
	l.mu.Unlock()
	http.SetCookie(rw, &http.Cookie{Name: sessionName, Value: t, Path: "/", MaxAge: int(sessionLife.Seconds()),
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode})
}

// recheck: das Passwort erneut verlangen (vor dem Löschen aller Einstellungen), mit derselben Bremse wie die Anmeldung.
func (l *loginState) recheck(ip, pw string) error {
	f, hash, wait, _ := l.admit(ip)
	if f == nil {
		return uiErrorf("too many attempts, wait %d s", "zu viele Versuche, bitte %d s warten", wait)
	}
	ok, busy := false, false
	if hash != "" {
		ok, busy = l.check(pw, hash)
	}
	if busy {
		l.uncount(f)
		return uiErrorf("too many attempts, wait %d s", "zu viele Versuche, bitte %d s warten", 5)
	}
	if !ok {
		sleepFn(failDelay)
		return uiErrorf("wrong password", "falsches Passwort")
	}
	l.mu.Lock()
	l.passedLocked(f)
	l.mu.Unlock()
	return nil
}

func (l *loginState) currentHash() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.hash
}

func (l *loginState) logout(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost { // a mere link must not sign anybody out
		fail(rw, http.StatusMethodNotAllowed, uiErrorf("POST only", "nur POST"))
		return
	}
	if c, err := sessionCookie(r); err == nil {
		l.mu.Lock()
		delete(l.sessions, tokenKey(c.Value))
		l.saveLocked()
		l.mu.Unlock()
	}
	for _, n := range []string{sessionName, legacySessionName} {
		http.SetCookie(rw, &http.Cookie{Name: n, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	}
	writeJSON(rw, map[string]bool{"ok": true})
}

// sameOrigin: Schreibende Anfragen mit Sitzungs-Cookie müssen von der eigenen Seite kommen (Origin bzw. Referer
// passt zum Host). Fehlen beide (curl, alte Programme), gilt die Anfrage als gleich: Browser schicken bei fetch/POST
// immer Origin mit, und nur Browser hängen das Cookie ungefragt an.
func sameOrigin(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return true
	}
	o := r.Header.Get("Origin")
	if o == "" || o == "null" {
		ref := r.Header.Get("Referer")
		if ref == "" {
			return o == ""
		}
		o = ref
	}
	u, err := url.Parse(o)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

// securityHeaders: strenge Richtlinie für die Oberfläche. Skripte nur aus eigenen Dateien; Stile auch inline
// (die Oberfläche setzt style-Attribute); Mikrofon nur für die eigene Seite (Raum einmessen).
func securityHeaders(h http.Header) {
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; "+
		"connect-src 'self'; media-src 'self'; font-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Permissions-Policy", "microphone=(self), geolocation=(self), camera=()")
}

// keyAuth: Anfrage mit API-Schlüssel.
func (w *webServer) keyAuth(rw http.ResponseWriter, r *http.Request, tok string, next http.Handler) {
	p := r.URL.Path
	scope := w.tokens.Check(tok)
	switch {
	case scope == "":
		fail(rw, http.StatusUnauthorized, uiErrorf("invalid API key", "API-Schlüssel ungültig"))
	case !(strings.HasPrefix(p, "/api/") || p == "/metrics") || sessionOnly(p) || p == "/api/login" || p == "/api/logout":
		fail(rw, http.StatusForbidden, uiErrorf("not allowed with an API key", "mit API-Schlüssel nicht erlaubt"))
	case scope == "read" && (!readOnlyOK(r) || !readKeyRoutes[p]):
		fail(rw, http.StatusForbidden, uiErrorf("read-only key", "Schlüssel darf nur lesen"))
	default:
		markAuthed(r)
		next.ServeHTTP(rw, r.WithContext(context.WithValue(r.Context(), keyScopeCtx{}, scope)))
	}
}

type keyScopeCtx struct{}

// keyScope: Umfang des API-Schlüssels der Anfrage ("read", "full"); "" bei einer angemeldeten Sitzung.
func keyScope(r *http.Request) string {
	s, _ := r.Context().Value(keyScopeCtx{}).(string)
	return s
}

// auth lässt nur die Anmeldeseite samt Gestaltung ohne Sitzung durch; die API antwortet mit 401, Seiten leiten um.
// API-Schlüssel (Authorization: Bearer) gelten nur für /api/ und /metrics, nicht für die Zugangsverwaltung.
func (w *webServer) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		securityHeaders(rw.Header())
		p := r.URL.Path
		if tok := bearer(r); tok != "" && w.tokens != nil {
			w.keyAuth(rw, r, tok, next)
			return
		}
		if !sameOrigin(r) {
			fail(rw, http.StatusForbidden, uiErrorf("cross-origin request", "fremde Herkunft"))
			return
		}
		switch {
		case p == "/api/login":
			w.login.login(rw, r)
			return
		case p == "/api/logout":
			w.login.logout(rw, r)
			return
		case p == "/api/first-password":
			w.firstPassword(rw, r)
			return
		case p == "/login.html" || p == "/login.js" || p == "/boot.js" || p == "/favicon.svg" || p == "/app.css":
			next.ServeHTTP(rw, r)
			return
		case w.login.valid(r):
			markAuthed(r)
			next.ServeHTTP(rw, r)
			return
		}
		if strings.HasPrefix(p, "/api/") || p == "/metrics" {
			fail(rw, http.StatusUnauthorized, errors.New("login"))
			return
		}
		http.Redirect(rw, r, "/login.html", http.StatusFound)
	})
}
