package main

import (
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Meldung an den Watchdog (watchdog.go): solange ein Wecker oder Timer klingelt oder der Sprachassistent zuhört
// oder spricht, alle 5 s "<Laufzeit> <Grund>" nach $AFTERPARTY_RUN/afterparty-busy (tmpfs, kein Flash).

// startWatchers: Uhr, Updates (update_auto.go) und die Meldung an den Watchdog.
func (a *app) startWatchers() {
	go a.watchClock()
	a.updates = newUpdater(a)
	go a.updates.Run()
	go a.watchBusy()
	if hw.OutputKeep != nil { // Ausgabe nach der ersten Nutzung offen halten (output_keep.go)
		go newOutputKeeper(hw.OutputKeep).Run(nil)
	}
	if a.sounds != nil {
		go a.sounds.defaultStartSound()
	}
}

func (a *app) watchdogBusy() string {
	if a.sch != nil && a.sch.State().Active {
		return "alarm"
	}
	if a.pl != nil {
		if k, _, _, _ := a.pl.Info(); k == "alarm" || k == "timer" {
			return k
		}
	}
	if a.voice != nil {
		if st := a.voice.Status().State; st != "" && st != "idle" && st != "off" {
			return "voice assistant"
		}
	}
	return ""
}

func (a *app) watchBusy() {
	f := filepath.Join(runDir, "afterparty-busy")
	was := false
	for range time.Tick(5 * time.Second) {
		why := a.watchdogBusy()
		up, ok := readUptime("/proc/uptime")
		switch {
		case why != "" && ok:
			os.WriteFile(f, []byte(strconv.Itoa(up)+" "+why+"\n"), 0o644)
			was = true
		case was:
			os.Remove(f)
			was = false
		}
	}
}
