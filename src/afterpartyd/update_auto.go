package main

// Update-Prüfung nach Plan und nächtliche Installation (Schalter "install updates automatically", Vorgabe aus), wie
// bei TECHO5: Prüfung 5 Minuten nach dem Start, dann alle 24 Stunden plus Zufall (bis 60 Minuten, damit nicht alle
// Lautsprecher GitHub im selben Moment fragen), dazu bei Verbindung von Home Assistant, Kanalwechsel und auf Knopfdruck.
// Installiert wird nur im Nachtfenster (Ortszeit, Vorgabe 02:00-05:00, Beginn je Nacht zufällig bis 60 Minuten
// später), höchstens einmal je Nacht, mit gestellter Uhr, wenn nichts spielt oder klingelt, nie eine Version, von der
// der Lautsprecher zurückgefallen ist, und nie ein Update, das die Hersteller-Software neu starten müsste (das hört man:
// dafür bleibt es bei der Installation von Hand). Ergebnis im Status (update_status in Home Assistant).

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	updateFirstCheck = 5 * time.Minute
	updateInterval   = 24 * time.Hour
	updateJitter     = 60 * time.Minute
	defaultWindow    = "02:00-05:00"
)

type updater struct {
	a           *app
	mu          sync.Mutex
	status      string
	offer       updateInfo
	checkErr    bool
	checked     time.Time
	next        time.Time
	night       string // Nacht (Datum des Fensterbeginns), in der schon installiert oder übersprungen wurde
	offsetNight string
	offset      time.Duration
	manualOnly  string // Version, die eine Installation von Hand braucht
	channel     string
	rnd         func(max time.Duration) time.Duration
	install     func() error               // nächtliche Installation starten (Tests ersetzen sie)
	fetch       func() (updateInfo, error) // Kanal fragen (Tests ersetzen es)
	checkMu     sync.Mutex                 // eine Prüfung zur Zeit
	active      int                        // laufende oder wartende Prüfungen
	notice      bool                       // status ist die Meldung vom Start (Rückfall, installiert)
}

func newUpdater(a *app) *updater {
	u := &updater{a: a, rnd: func(max time.Duration) time.Duration { return rand.N(max) }}
	u.install = func() error { return a.startUpdateMode(true) }
	u.fetch = a.checkUpdate
	u.next = a.clock().Add(updateFirstCheck)
	u.channel = a.channel()
	u.status = u.startupStatus()
	u.notice = u.status != ""
	return u
}

// parseWindow: "HH:MM-HH:MM" (leer = Vorgabe) in Minuten nach Mitternacht.
func parseWindow(s string) (int, int, error) {
	if s == "" {
		s = defaultWindow
	}
	bad := uiErrorf("time window as HH:MM-HH:MM", "Zeitfenster als HH:MM-HH:MM")
	from, to, ok := strings.Cut(s, "-")
	if !ok {
		return 0, 0, bad
	}
	var m [2]int
	for i, p := range []string{from, to} {
		h, mi, ok := strings.Cut(p, ":")
		hh, e1 := strconv.Atoi(h)
		mm, e2 := strconv.Atoi(mi)
		if !ok || e1 != nil || e2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 || len(mi) != 2 {
			return 0, 0, bad
		}
		m[i] = hh*60 + mm
	}
	if m[0] == m[1] {
		return 0, 0, bad
	}
	return m[0], m[1], nil
}

func (u *updater) Status() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.status
}

func (u *updater) Offer() updateInfo {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.offer
}

func (u *updater) setStatus(s string) {
	u.mu.Lock()
	changed := u.status != s
	u.status = s
	u.mu.Unlock()
	if changed {
		logf("Update status: %s", s)
		u.a.emit("update", nil)
	}
}

// Run prüft alle 30 s, ob eine Prüfung oder eine nächtliche Installation fällig ist.
func (u *updater) Run() {
	unlisten := u.a.Listen(func(kind string, _ map[string]any) {
		if kind == "settings" && u.a.channel() != u.channelSeen() {
			go u.Check()
		}
	})
	defer unlisten()
	for {
		u.tick(u.a.clock())
		time.Sleep(30 * time.Second)
	}
}

func (u *updater) channelSeen() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.channel
}

func (u *updater) tick(now time.Time) {
	u.mu.Lock()
	due := !now.Before(u.next)
	u.mu.Unlock()
	if due {
		u.check(true)
	}
	u.autoTick(u.a.sch.Now())
}

// Trigger: Prüfung, wenn Home Assistant sich verbindet (Zustände abonniert), höchstens alle 10 Minuten und nicht,
// während eine angestoßene noch läuft.
func (u *updater) Trigger() {
	u.mu.Lock()
	skip := u.active > 0 || !u.checked.IsZero() && u.a.clock().Sub(u.checked) < 10*time.Minute
	if !skip {
		u.active++ // schon hier, damit ein zweiter Anstoß sie sieht
	}
	u.mu.Unlock()
	if !skip {
		go u.run(false)
	}
}

// Check fragt den Kanal jetzt (Knopf, Kanalwechsel, Weboberfläche); der Plan bleibt.
func (u *updater) Check() (updateInfo, error) { return u.check(false) }

func (u *updater) check(scheduled bool) (updateInfo, error) {
	u.mu.Lock()
	u.active++
	u.mu.Unlock()
	return u.run(scheduled)
}

// run: eine Prüfung zur Zeit (active ist schon gezählt); nur die geplante (scheduled) setzt die nächste, sonst liefe
// der Plan nie.
func (u *updater) run(scheduled bool) (updateInfo, error) {
	defer func() {
		u.mu.Lock()
		u.active--
		u.mu.Unlock()
	}()
	u.checkMu.Lock()
	defer u.checkMu.Unlock()
	info, err := u.fetch()
	now := u.a.clock()
	u.mu.Lock()
	if err == nil || u.offer.Latest == "" {
		u.offer = info // eine misslungene Prüfung behält das letzte Angebot
	}
	u.checked, u.channel = now, info.Channel
	if scheduled {
		u.next = now.Add(updateInterval + u.rnd(updateJitter))
	}
	u.checkErr = err != nil && !errors.Is(err, errNoRelease)
	notice := u.notice
	u.mu.Unlock()
	switch {
	case errors.Is(err, errNoRelease):
		u.setResult(english(err))
	case err != nil:
		u.setResult("check failed: " + english(err))
	case info.Available:
		u.setResult(info.Latest + " available")
	case info.KeyMismatch:
		u.setResult(info.Latest + " published, but not signed with this speaker's update key")
	case !notice && !info.CheckOff:
		u.setResult("up to date (" + info.Current + ")")
	}
	u.a.emit("update", nil)
	return info, err
}

// setResult: Ergebnis einer Prüfung; ersetzt auch die Meldung vom Start.
func (u *updater) setResult(s string) {
	u.mu.Lock()
	u.notice = false
	u.mu.Unlock()
	u.setStatus(s)
}

// startupStatus: Ergebnis des letzten Updates nach dem Neustart (installiert oder zurückgefallen), einmal gemeldet.
// update-reported hält "<Version>|<Inhalt von update-rolledback>" vom letzten Mal.
func (u *updater) startupStatus() string {
	cur := currentVersion()
	rb := strings.TrimSpace(readSmall(filepath.Join(dataDir, "update-rolledback")))
	rep := filepath.Join(dataDir, "update-reported")
	last := strings.TrimSpace(readSmall(rep))
	mark := cur + "|" + rb
	if last == mark {
		return ""
	}
	os.WriteFile(rep, []byte(mark+"\n"), 0o644)
	lastVer, lastRB, ok := strings.Cut(last, "|")
	switch {
	case !ok: // erster Start mit dieser Fassung: nichts zu melden
		return ""
	case rb != "" && rb != lastRB:
		f := strings.Fields(rb)
		reason := strings.Join(f[min(1, len(f)):], " ")
		if reason == "" {
			reason = "services failed after the update"
		}
		held := strings.TrimSpace(readSmall(filepath.Join(dataDir, "update-heldback")))
		return fmt.Sprintf("rolled back from %s to %s: %s", orUnknown(held), cur, reason)
	case cur != lastVer:
		return "installed " + cur
	}
	return ""
}

func readSmall(p string) string {
	b, _ := os.ReadFile(p)
	if len(b) > 256 {
		b = b[:256]
	}
	return string(b)
}

func orUnknown(s string) string {
	if s == "" {
		return "?"
	}
	return s
}
