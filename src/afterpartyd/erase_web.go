package main

import (
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Auslöser Weboberfläche: POST /api/system/erase {"password"} (System > Sicherung & Update). Nur mit Anmeldung im
// Browser, nie mit API-Schlüssel (sessionOnlyPaths), und nur mit dem aktuellen Passwort, gebremst wie die Anmeldung.
// Weder Home Assistant noch die ESPHome-API können es auslösen (keine Aktion in app.Do).
//
// Danach: GET /api/first-password {"open"} sagt der Anmeldeseite, dass sie ein neues Passwort setzen lässt;
// POST /api/first-password {"password"} setzt es einmal (solange der Merker liegt und kein Passwort gilt) und meldet
// gleich an. Nicht aus dem Netz des Einrichtungs-Zugangspunkts (offen für jeden in Reichweite), nur unter einer
// eigenen Adresse oder einem eigenen Namen des Lautsprechers (gegen DNS-Rebinding: eine fremde Seite, deren Name auf
// den Lautsprecher zeigt) und nur in den 10 Minuten nach einem kurzen Druck der Taste ClaimButton (Reset) am Gerät.
// Vor dieser Änderung hatte ein Lautsprecher immer ein Passwort (install.sh oder ein erzeugtes, nur für root lesbar);
// ohne den Tastendruck könnte jeder im Netz einen gelöschten Lautsprecher übernehmen. Der Merker password-open allein
// erlaubt deshalb nichts, er gilt nur zusammen mit diesem Fenster.

// claimWindow: so lange nach dem Tastendruck darf das erste Passwort gesetzt werden.
const claimWindow = 10 * time.Minute

var firstClaim struct {
	mu    sync.Mutex
	until time.Time
}

// claimNeeded: verlangt das Gerät den Tastendruck?
func claimNeeded() bool { return hw.Erase != nil && hw.Erase.ClaimButton != "" }

// claimLeft: verbleibende Zeit des Fensters (ohne verlangten Tastendruck immer offen).
func claimLeft(now time.Time) time.Duration {
	if !claimNeeded() {
		return claimWindow
	}
	firstClaim.mu.Lock()
	defer firstClaim.mu.Unlock()
	if d := firstClaim.until.Sub(now); d > 0 {
		return d
	}
	return 0
}

func setClaim(until time.Time) {
	firstClaim.mu.Lock()
	firstClaim.until = until
	firstClaim.mu.Unlock()
}

// claimButton: aus onButton (die Taste wirkt außerdem wie sonst). Öffnet das Fenster nur, solange kein Passwort gilt
// und der Druck nachweislich vom Gerät kommt (pressProof, einmal verbraucht).
func (a *app) claimButton(name string, pr pressProof) {
	if !claimNeeded() || name != hw.Erase.ClaimButton || !passwordOpen(a.cfg) || a.cfg.Get("WEB_PASSWORD_HASH", "") != "" {
		return
	}
	if !pr.ok() {
		logf("Web interface: %s button not accepted for the new password: %v", name, pr.err)
		return
	}
	setClaim(time.Now().Add(claimWindow))
	logf("Web interface: %s button pressed, the sign-in page accepts a new password for %d minutes", name, int(claimWindow.Minutes()))
}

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
	// Ergebnis des letzten Löschens zur Kenntnis genommen (Weboberfläche, "Verstanden")
	post("/api/system/erase-result", func(*http.Request) error {
		if err := os.Remove(filepath.Join(dataDir, eraseResultName)); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	})
}

var firstPasswordMu sync.Mutex

func (w *webServer) firstPassword(rw http.ResponseWriter, r *http.Request) {
	firstPasswordMu.Lock()
	defer firstPasswordMu.Unlock()
	cfg := w.app.cfg
	open := passwordOpen(cfg) && w.login.currentHash() == ""
	left := claimLeft(time.Now())
	switch {
	case r.Method == http.MethodGet:
		writeJSON(rw, map[string]any{"open": open, "button": claimNeeded(), "seconds": int(left.Seconds())})
		return
	case r.Method != http.MethodPost:
		http.Error(rw, "POST required", http.StatusMethodNotAllowed)
		return
	case !open:
		fail(rw, http.StatusConflict, uiErrorf("a password is already set: sign in", "Ein Passwort ist schon gesetzt: bitte anmelden"))
		return
	case !speakerHost(r, cfg):
		fail(rw, http.StatusForbidden, uiErrorf("open the speaker by its IP address or as http://%s.local/ to set the password",
			"Den Lautsprecher über seine IP-Adresse oder als http://%s.local/ öffnen, um das Passwort zu setzen", hostName(cfg)))
		return
	case fromSetupNet(r):
		fail(rw, http.StatusForbidden, uiErrorf("set the password from your own network, not from the speaker's setup network",
			"Das Passwort aus dem eigenen Netz setzen, nicht aus dem Einrichtungsnetz des Lautsprechers"))
		return
	case left <= 0:
		fail(rw, http.StatusForbidden, uiErrorf("press the reset button on the speaker briefly first, then set the password within 10 minutes",
			"Zuerst die Reset-Taste am Lautsprecher kurz drücken, dann das Passwort binnen 10 Minuten setzen"))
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
	setClaim(time.Time{})
	w.login.setHash(h)
	w.login.startSession(rw, nil)
	logf("Web interface: new password set on the sign-in page")
	writeJSON(rw, map[string]bool{"ok": true})
}

// fromSetupNet: kam die Anfrage über den Einrichtungs-Zugangspunkt? Geprüft werden die eigene Adresse der Verbindung
// und die Gegenstelle; was sich nicht lesen lässt, gilt als von dort (für das erste Passwort).
func fromSetupNet(r *http.Request) bool { return setupNetAddr(r, true) }

// setupNetAddr: strict = auch Unlesbares zählt als aus dem Einrichtungsnetz.
func setupNetAddr(r *http.Request, strict bool) bool {
	if hw.Erase == nil || hw.Erase.SetupNet == "" {
		return false
	}
	pfx, err := netip.ParsePrefix(hw.Erase.SetupNet)
	if err != nil {
		return strict
	}
	addrs := []string{r.RemoteAddr}
	if la, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok && la != nil {
		addrs = append(addrs, la.String())
	} else if strict {
		return true
	}
	for _, a := range addrs {
		ap, err := netip.ParseAddrPort(a)
		if err != nil {
			if strict {
				return true
			}
			continue
		}
		if pfx.Contains(ap.Addr().Unmap()) {
			return true
		}
	}
	return false
}

// setupNetGuard: die ganze Weboberfläche ist über den Einrichtungs-Zugangspunkt nicht zu erreichen (offen für jeden
// in Reichweite; die Einrichtung des Herstellers dort braucht sie nicht). Die Firewall verwirft ihre Ports auf p2p0
// schon, außer denen, die der Hersteller selbst braucht (HTTPS auf 443); für die gilt dies hier. Eine echte
// Verbindung trägt immer beide Adressen; Anfragen ohne (nur Tests) gelten hier nicht als aus diesem Netz.
func setupNetGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if setupNetAddr(r, false) {
			http.Error(rw, "not available on the speaker's setup network", http.StatusForbidden)
			return
		}
		next.ServeHTTP(rw, r)
	})
}

// speakerHost: nennt die Anfrage den Lautsprecher bei einer Adresse oder einem seiner eigenen Namen (Host-Kopfzeile,
// wie ownHost bei der Umleitung auf HTTPS)? Eine Seite unter fremdem Namen, der auf den Lautsprecher zeigt
// (DNS-Rebinding), fällt so heraus.
func speakerHost(r *http.Request, cfg *shellConfig) bool {
	h := r.Host
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	h = strings.TrimSuffix(strings.Trim(h, "[]"), ".")
	if _, err := netip.ParseAddr(h); err == nil {
		return true
	}
	return ownHost(h, "", []string{"localhost", hostName(cfg), strings.TrimSpace(cfg.Get("ACME_DOMAIN", ""))})
}
