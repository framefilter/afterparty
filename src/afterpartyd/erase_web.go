package main

import (
	"net"
	"net/http"
	"net/netip"
	"os"
	"sync"
)

// Auslöser Weboberfläche: POST /api/system/erase {"password"} (System > Sicherung & Update). Nur mit Anmeldung im
// Browser, nie mit API-Schlüssel (sessionOnlyPaths), und nur mit dem aktuellen Passwort, gebremst wie die Anmeldung.
// Weder Home Assistant noch die ESPHome-API können es auslösen (keine Aktion in app.Do).
//
// Danach: GET /api/first-password {"open"} sagt der Anmeldeseite, dass sie ein neues Passwort setzen lässt;
// POST /api/first-password {"password"} setzt es einmal (solange der Merker liegt und kein Passwort gilt) und meldet
// gleich an. Nicht aus dem Netz des Einrichtungs-Zugangspunkts (offen für jeden in Reichweite).

func (w *webServer) eraseRoutes(mux *http.ServeMux) {
	post := postRoute(mux)
	post("/api/system/erase", func(r *http.Request) error {
		var v struct {
			Password string `json:"password"`
		}
		if err := decode(r, &v); err != nil {
			return err
		}
		if err := w.login.recheck(clientIP(r), v.Password); err != nil {
			return err
		}
		return w.app.startErase("web")
	})
}

var firstPasswordMu sync.Mutex

func (w *webServer) firstPassword(rw http.ResponseWriter, r *http.Request) {
	firstPasswordMu.Lock()
	defer firstPasswordMu.Unlock()
	cfg := w.app.cfg
	open := passwordOpen(cfg) && w.login.currentHash() == ""
	switch {
	case r.Method == http.MethodGet:
		writeJSON(rw, map[string]bool{"open": open})
		return
	case r.Method != http.MethodPost:
		http.Error(rw, "POST required", http.StatusMethodNotAllowed)
		return
	case !open:
		fail(rw, http.StatusConflict, uiErrorf("a password is already set: sign in", "Ein Passwort ist schon gesetzt: bitte anmelden"))
		return
	case fromSetupNet(r):
		fail(rw, http.StatusForbidden, uiErrorf("set the password from your own network, not from the speaker's setup network",
			"Das Passwort aus dem eigenen Netz setzen, nicht aus dem Einrichtungsnetz des Lautsprechers"))
		return
	}
	var v struct {
		Password string `json:"password"`
	}
	if err := decode(r, &v); err != nil {
		fail(rw, http.StatusBadRequest, err)
		return
	}
	if err := checkNewPassword(v.Password); err != nil {
		fail(rw, http.StatusBadRequest, err)
		return
	}
	h, err := storePassword(cfg, v.Password)
	if err != nil {
		fail(rw, http.StatusInternalServerError, err)
		return
	}
	os.Remove(passwordOpenFile(cfg))
	w.login.setHash(h)
	w.login.startSession(rw, nil)
	logf("Web interface: new password set on the sign-in page")
	writeJSON(rw, map[string]bool{"ok": true})
}

// fromSetupNet: kam die Anfrage über den Einrichtungs-Zugangspunkt (eigene Adresse in dessen Netz)?
func fromSetupNet(r *http.Request) bool {
	if hw.Erase == nil || hw.Erase.SetupNet == "" {
		return false
	}
	pfx, err := netip.ParsePrefix(hw.Erase.SetupNet)
	la, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if err != nil || !ok {
		return false
	}
	ap, err := netip.ParseAddrPort(la.String())
	return err == nil && pfx.Contains(ap.Addr().Unmap())
}
