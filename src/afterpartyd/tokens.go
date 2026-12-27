package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// API-Schlüssel für Skripte, andere Afterparty (Geräte-Übersicht) und Prometheus: "Authorization: Bearer lf_<64 Hex>". Gespeichert wird nur der SHA-256 des Schlüssels
// (/data/afterparty/tokens.json); der Schlüssel selbst wird nur einmal beim Anlegen angezeigt.
// Umfang "read": nur lesen (GET, /api/events, /metrics); "full": alles außer Zugangsverwaltung (Schlüssel,
// SSH-Schlüssel, Web-Passwort), die braucht eine angemeldete Sitzung.

const tokenPrefix = "lf_"

type apiToken struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Scope    string    `json:"scope"` // read | full
	Hash     string    `json:"hash,omitempty"`
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"lastUsed"`
}

type tokenStore struct {
	mu    sync.Mutex
	path  string
	list  []apiToken
	dirty bool
	held  bool // Entfernen der alten Schlüssel nicht gespeichert (migrateAPIKeys): keiner gilt, keiner kommt dazu
}

func loadTokens(path string) *tokenStore {
	ts := &tokenStore{path: path}
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &ts.list)
	}
	return ts
}

func (ts *tokenStore) saveLocked() error {
	if ts.path == "" {
		return nil
	}
	b, _ := json.MarshalIndent(ts.list, "", "  ")
	if err := writePrivate(ts.path, b); err != nil {
		return err
	}
	ts.dirty = false
	return nil
}

// Create legt einen Schlüssel an und liefert ihn im Klartext (einmalig).
func (ts *tokenStore) Create(name, scope string) (string, apiToken, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 60 {
		return "", apiToken{}, uiErrorf("name required (at most 60 characters)", "Name nötig (höchstens 60 Zeichen)")
	}
	if scope != "read" && scope != "full" {
		return "", apiToken{}, uiErrorf("scope read or full", "Umfang read oder full")
	}
	if ts.isHeld() {
		return "", apiToken{}, uiErrorf("old API keys could not be removed yet; restart the speaker, then create the key",
			"alte API-Schlüssel ließen sich noch nicht entfernen; den Lautsprecher neu starten, dann den Schlüssel anlegen")
	}
	b := make([]byte, 32)
	rand.Read(b)
	tok := tokenPrefix + hex.EncodeToString(b)
	t := apiToken{ID: newID(), Name: name, Scope: scope, Hash: tokenKey(tok), Created: time.Now()}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if len(ts.list) >= 50 {
		return "", apiToken{}, uiErrorf("at most 50 keys", "höchstens 50 Schlüssel")
	}
	ts.list = append(ts.list, t)
	if err := ts.saveLocked(); err != nil {
		return "", apiToken{}, err
	}
	t.Hash = ""
	return tok, t, nil
}

func (ts *tokenStore) Delete(id string) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for i, t := range ts.list {
		if t.ID == id {
			ts.list = append(ts.list[:i], ts.list[i+1:]...)
			return ts.saveLocked()
		}
	}
	return uiErrorf("key %q does not exist", "Schlüssel %q gibt es nicht", id)
}

// List liefert die Schlüssel ohne Hash.
func (ts *tokenStore) List() []apiToken {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	out := make([]apiToken, 0, len(ts.list))
	for _, t := range ts.list {
		t.Hash = ""
		out = append(out, t)
	}
	return out
}

// Check prüft einen Schlüssel und liefert seinen Umfang ("" = ungültig).
func (ts *tokenStore) Check(tok string) string {
	if !strings.HasPrefix(tok, tokenPrefix) || len(tok) != len(tokenPrefix)+64 {
		return ""
	}
	k := tokenKey(tok)
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.held {
		return ""
	}
	for i := range ts.list {
		if subtle.ConstantTimeCompare([]byte(ts.list[i].Hash), []byte(k)) == 1 {
			if time.Since(ts.list[i].LastUsed) > time.Minute { // nicht bei jeder Anfrage schreiben
				ts.list[i].LastUsed = time.Now()
				ts.dirty = true
			}
			return ts.list[i].Scope
		}
	}
	return ""
}

// migrateAPIKeys: Umzug auf "nur ESPHome" (settingsSchema 2). Bis dahin waren API-Schlüssel aus, solange Home Assistant
// über ESPHome angebunden war; jetzt gelten sie in jedem Fall (Skripte, andere Lautsprecher, Prometheus). Schlüssel aus
// dieser Zeit lebten sonst still wieder auf, auch längst vergessene: Auf einem solchen Lautsprecher (Markierung
// APIKeysPurge, gesetzt beim Laden) werden alle entfernt; welcher Schlüssel wofür angelegt wurde, ist nicht gespeichert,
// und keiner ging dort zuletzt. Mit der alten Anbindung galten sie und bleiben. Die Markierung geht erst aus der Datei,
// wenn das Entfernen gespeichert ist; bis dahin gilt kein Schlüssel (fail closed), und der nächste Start versucht es
// erneut. Läuft direkt nach loadStore, vor allem, was die Einstellungen speichert.
func migrateAPIKeys(st *store, ts *tokenStore) {
	if !st.Snapshot().APIKeysPurge {
		return
	}
	ts.mu.Lock()
	n := len(ts.list)
	ts.list = nil
	err := ts.saveLocked()
	ts.held = err != nil
	ts.mu.Unlock()
	if err != nil {
		logf("API keys: removing %d old keys failed, no key is accepted until a restart removes them: %v", n, err)
		return
	}
	if n > 0 {
		logf("API keys: %d removed; they were off while Home Assistant used ESPHome and now work again, create new ones where needed", n)
	}
	logSave("settings", st.Update(func(s *Settings) { s.APIKeysPurge = false }))
}

func (ts *tokenStore) isHeld() bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.held
}

// flush schreibt "zuletzt benutzt" gelegentlich (Hintergrundlauf).
func (ts *tokenStore) flush() {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.dirty {
		ts.saveLocked()
	}
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if t, ok := strings.CutPrefix(h, "Bearer "); ok {
		return strings.TrimSpace(t)
	}
	return ""
}

// Zugangsverwaltung nur mit angemeldeter Sitzung, nie mit einem API-Schlüssel.
func sessionOnly(path string) bool {
	return strings.HasPrefix(path, "/api/tokens") || strings.HasPrefix(path, "/api/ssh-keys") || strings.HasPrefix(path, "/api/peers") ||
		strings.HasPrefix(path, "/api/voice/wake-words/") || path == "/api/settings/device" || path == "/api/settings/https" || path == "/api/restore" || path == "/api/backup" ||
		sessionOnlyPaths[path]
}

// sessionOnlyPaths: Zugangsdaten zu anderen Diensten (Home Assistant), Anbindung und Schlüssel der ESPHome-API,
// Mikrofon (auch sein Pegel) und Updates. Ein entwendeter
// API-Schlüssel könnte sonst das Token umleiten, das Mikrofon an einen anderen Ort schicken oder Updates zurückdrehen.
var sessionOnlyPaths = map[string]bool{
	"/api/settings/homeAssistant": true, "/api/settings/voice": true,
	"/api/settings/update": true, "/api/settings/haLink": true, "/api/esphome/key": true, "/api/ha/test": true, "/api/update/upload": true, "/api/update/rollback": true,
	"/api/audio/level": true, "/api/system/erase": true, "/api/system/erase-result": true, "/api/first-password": true, "/api/ssh": true, "/api/confirm": true,
	// Protokolle und Diagnosepaket (Adressen, Namen, Fehlermeldungen) und das Ziel der Protokolle
	"/api/diag": true, "/api/logs": true, "/api/logs/names": true, "/api/logs/stream": true, "/api/settings/syslog": true,
	// was private Quellen abruft oder ausgibt (Vorlagen mit dem Token von Home Assistant, Kalender, beliebige
	// Adressen im Netz), das Netz durchsucht oder das Mikrofon nutzt: nur die Oberfläche
	"/api/briefing/preview": true, "/api/briefing/check-calendar": true, "/api/ha/options": true, "/api/discover": true,
	"/api/wifi/scan": true, "/api/voice/wake-test": true,
}

// readOnlyOK: was ein Schlüssel mit Umfang "read" darf.
func readOnlyOK(r *http.Request) bool {
	return r.Method == http.MethodGet || r.Method == http.MethodHead
}
