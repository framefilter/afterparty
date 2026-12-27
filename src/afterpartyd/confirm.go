package main

// Was jemandem mit einer offenen Browser-Sitzung (30 Tage gültig) nicht reichen darf: SSH einschalten, einen SSH-Schlüssel
// eintragen, eine Sicherung zurückspielen, das Passwort ändern. Dafür noch einmal das aktuelle Passwort. Und das erste
// Passwort nach dem Löschen setzt nur, wer am Lautsprecher eine Taste drückt.

import (
	"net/http"
	"net/url"
	"sync"
	"time"
)

// confirm prüft das aktuelle Passwort, gebremst wie die Anmeldung.
func (w *webServer) confirm(r *http.Request, pw string) error {
	return w.login.recheck(clientIP(r), pw)
}

// changePassword: ein neues Web-Passwort, mit dem jetzigen bestätigt.
func (w *webServer) changePassword(r *http.Request, pw, current string) error {
	if err := checkNewPassword(pw); err != nil {
		return err
	}
	if err := w.confirm(r, current); err != nil {
		return err
	}
	h, err := storePassword(w.app.cfg, pw)
	if err != nil {
		return err
	}
	w.login.setHash(h)
	return nil
}

// confirmHeader: für Anfragen, deren Rumpf eine Datei ist (prozentkodiert).
const confirmHeader = "X-Confirm-Password"

func (w *webServer) confirmByHeader(r *http.Request) error {
	pw, err := url.PathUnescape(r.Header.Get(confirmHeader))
	if err != nil {
		return uiErrorf("wrong password", "falsches Passwort")
	}
	return w.confirm(r, pw)
}

// firstPress: der Tastendruck vor dem ersten Passwort. Er gilt für das Gerät (IP), das als Einziges darauf wartet.
type firstPress struct {
	mu      sync.Mutex
	ip      string
	until   time.Time
	pressed bool
}

const firstPressWait = time.Minute

// allow: hat ip den Druck schon? Sonst wartet der Lautsprecher ab jetzt eine Minute darauf.
func (f *firstPress) allow(ip string, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	waiting := now.Before(f.until)
	if waiting && f.ip != ip { // ein Druck gälte sonst vielleicht dem falschen Gerät: dann keinem
		f.ip, f.pressed, f.until = "", false, now.Add(firstPressWait) // jede Anfrage von neuem: wer dauernd fragt, kommt nie allein dran
		return errTwoDevices
	}
	if waiting && f.pressed {
		return nil
	}
	if !waiting {
		f.ip, f.until, f.pressed = ip, now.Add(firstPressWait), false
	}
	return errPressNeeded
}

var errTwoDevices = uiErrorf("two devices are trying to set the password: close the other page, or wait a minute, then try again", "Zwei Geräte versuchen, das Passwort zu setzen: die andere Seite schließen oder eine Minute warten, dann noch einmal versuchen")

var errPressNeeded = uiErrorf("press a button on the speaker (not the volume dial or reset)", "Eine Taste am Lautsprecher drücken (nicht Drehrad oder Reset)")

// waiting: der Ring funkelt so lange (setupScene).
func (f *firstPress) waiting(now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return now.Before(f.until) && !f.pressed && f.ip != ""
}

func (f *firstPress) takesPress(name string, now time.Time) bool {
	if !setupButton(name) || !f.waiting(now) {
		return false
	}
	f.mu.Lock()
	f.pressed, f.until = true, now.Add(firstPressWait)
	f.mu.Unlock()
	return true
}

func (f *firstPress) done() {
	f.mu.Lock()
	f.until, f.pressed = time.Time{}, false
	f.mu.Unlock()
}
