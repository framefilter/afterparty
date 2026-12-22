package main

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// heldBack: Version, von der der Lautsprecher zuletzt zurückgefallen ist (apply-update.sh rollback).
func heldBack() string {
	return strings.TrimSpace(readSmall(filepath.Join(dataDir, "update-heldback")))
}

// busyForUpdate: spielt, klingelt oder spricht etwas, oder läuft noch die Beobachtung eines Updates?
func (a *app) busyForUpdate() string {
	if s := a.src.Active(); s != "" {
		return s + " playing"
	}
	if k, _, _, _ := a.pl.Info(); k != "" {
		return k + " playing"
	}
	if a.sch.State().Active {
		return "alarm"
	}
	if a.voice != nil {
		if st := a.voice.Status().State; st != "" && st != "idle" && st != "off" {
			return "voice assistant " + st
		}
	}
	if _, err := os.Stat(filepath.Join(dataDir, "update-pending")); err == nil {
		return "previous update still on watch"
	}
	return ""
}

// inWindow: liegt local im Nachtfenster dieser Nacht (Beginn um offset verschoben)? night: Datum des Fensterbeginns.
func inWindow(local time.Time, from, to int, offset time.Duration) (bool, string) {
	m := local.Hour()*60 + local.Minute()
	start := local
	if to < from && m < to { // Fenster über Mitternacht, jetzt nach Mitternacht: begonnen am Vortag
		start = local.AddDate(0, 0, -1)
	}
	night := start.Format("2006-01-02")
	in := (from < to && m >= from && m < to) || (to < from && (m >= from || m < to))
	if !in {
		return false, night
	}
	since := (m - from + 24*60) % (24 * 60)
	return time.Duration(since)*time.Minute >= offset, night
}

// nightOffset: Verschiebung des Fensterbeginns, neu je Nacht, so dass bis zum Ende mindestens 30 Minuten bleiben.
func (u *updater) nightOffset(night string, from, to int) time.Duration {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.offsetNight != night {
		span := time.Duration((to-from+24*60)%(24*60)) * time.Minute
		max := min(updateJitter, span-30*time.Minute)
		u.offset, u.offsetNight = 0, night
		if max > 0 {
			u.offset = u.rnd(max)
		}
	}
	return u.offset
}

// autoTick: nächtliche Installation, wenn eingeschaltet und alles passt.
func (u *updater) autoTick(local time.Time) {
	set := u.a.st.Snapshot().Update
	from, to, err := parseWindow(set.AutoWindow)
	if !set.Auto || err != nil {
		return
	}
	in, night := inWindow(local, from, to, u.nightOffset(local.Format("2006-01-02"), from, to))
	u.mu.Lock()
	offer, done, manual := u.offer, u.night == night, u.manualOnly
	u.mu.Unlock()
	if !in || done || !offer.Available {
		return
	}
	skip := func(why string) {
		u.mu.Lock()
		u.night = night
		u.mu.Unlock()
		u.setStatus("auto-install of " + offer.Latest + " skipped tonight: " + why)
	}
	switch {
	case offer.Latest == heldBack():
		skip("rolled back from this version before (install it by hand)")
	case offer.Latest == manual:
		skip("it needs a manual install (it restarts the stock software)")
	case !orZero(u.a.clkFn).Synced || u.a.clock().Year() < 2025:
		// noch nicht bestätigt (nach einem Neustart misst der Dienst erst): später in dieser Nacht noch einmal
		u.setStatus("auto-install of " + offer.Latest + " waiting for the clock to be confirmed")
	case u.a.busyForUpdate() != "":
		return // später in dieser Nacht noch einmal
	default:
		u.mu.Lock()
		u.night = night
		u.mu.Unlock()
		logf("Update: automatic install of %s", offer.Latest)
		u.setStatus("installing " + offer.Latest + " (automatic)")
		if err := u.install(); err != nil {
			u.setStatus("installing " + offer.Latest + " failed: " + english(err))
		}
	}
}

// vendorFilesStaged: bringt die Stufe Dateien, nach denen die Hersteller-Software neu startet (hw.UpdateFiles)?
func vendorFilesStaged(stage string) string {
	for _, f := range hw.UpdateFiles {
		if _, err := os.Stat(filepath.Join(stage, f)); err == nil {
			return f
		}
	}
	return ""
}

// autoRefuses: nachts nichts in Kraft setzen, was die Hersteller-Software neu startet (Ton, Ring).
func (u *updater) autoRefuses(stage, version string) error {
	f := vendorFilesStaged(stage)
	if f == "" {
		return nil
	}
	u.mu.Lock()
	u.manualOnly = version
	u.mu.Unlock()
	return uiErrorf("%s changes %s, which restarts the stock software: install it by hand",
		"%s ändert %s, das startet die Hersteller-Software neu: von Hand installieren", version, f)
}

// updateOutcome: Ergebnis eines Updates in den Status (ohne Updater, z. B. in Tests: nur ins Protokoll).
func (a *app) updateOutcome(s string) {
	if a.updates != nil {
		a.updates.setStatus(s)
		return
	}
	logf("Update status: %s", s)
}
