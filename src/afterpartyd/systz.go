package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Zeitzone des Betriebssystems. Wecker und Zeitpläne rechnen in afterpartyd mit der eingestellten Zone; Uhrzeit
// der Protokolle, "date", die Hersteller-Software und alle Dienste nehmen aber die des Systems. Auf dem Invoke ist das
// /etc/localtime -> /data/localtime -> /usr/share/zoneinfo/<Zone> (Werkseinstellung: America/Los_Angeles). Ohne
// Abgleich lief das Gerät deshalb auf Pazifikzeit, obwohl eine andere Zone eingestellt war.

type sysZone struct {
	link    string // beschreibbarer Link, auf den /etc/localtime zeigt ("" = Zielgerät führt die Zone selbst)
	zoneDir string // Zeitzonen-Dateien des Systems
}

// Apply richtet den Link auf die Zone tz aus (atomar: neuer Link, dann umbenennen). Unbekannte Zonen und Namen,
// die aus dem Zeitzonen-Verzeichnis führen, lehnt es ab und lässt den Link unverändert.
func (z sysZone) Apply(tz string) error {
	if z.link == "" {
		return nil
	}
	if tz == "" || filepath.IsAbs(tz) || filepath.Clean(tz) != tz || strings.HasPrefix(tz, "..") {
		return uiErrorf("invalid time zone %q", "Zeitzone %q ungültig", tz)
	}
	target := filepath.Join(z.zoneDir, tz)
	if fi, err := os.Stat(target); err != nil || !fi.Mode().IsRegular() {
		return uiErrorf("time zone %q is missing from the system (%s)", "Zeitzone %q fehlt im System (%s)", tz, z.zoneDir)
	}
	if cur, err := os.Readlink(z.link); err == nil && cur == target {
		return nil
	}
	tmp := filepath.Join(filepath.Dir(z.link), fmt.Sprintf(".localtime.%d", os.Getpid()))
	_ = os.Remove(tmp)
	if err := os.Symlink(target, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, z.link); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// applyZone gleicht die Systemzone an die Einstellung an und hält TIMEZONE in der Shell-Konfiguration gleich
// (install.sh übernimmt sie bei einer Neuinstallation).
func (a *app) applyZone() {
	tz := a.st.Snapshot().Timezone
	if err := hwZone().Apply(tz); err != nil {
		logf("System time zone: %v", err)
		return
	}
	if a.cfg != nil && a.cfg.Get("TIMEZONE", "") != tz {
		if err := a.cfg.Set(map[string]string{"TIMEZONE": tz}); err != nil {
			logf("System time zone: configuration: %v", err)
		}
	}
}

// settingsChanged übernimmt geänderte Einstellungen, die außerhalb des Speichers wirken (Quellen-Regler, Systemzone).
func (a *app) settingsChanged(kind string, _ map[string]any) {
	if kind == "settings" {
		a.mix.SetTrims(a.st.Snapshot().Sources.Trims())
		a.applyZone()
	}
}

// setProcessZone stellt die Zone dieses Prozesses (Zeitstempel der Protokolle) ein. Nur beim Start aufrufen, bevor
// andere Goroutinen laufen: time.Local ist nicht gegen gleichzeitigen Zugriff geschützt.
func setProcessZone(tz string) {
	if loc, err := time.LoadLocation(tz); err == nil {
		time.Local = loc
	}
}

func hwZone() sysZone {
	if hw.ZoneLink == "" {
		return sysZone{}
	}
	return sysZone{link: hw.ZoneLink, zoneDir: "/usr/share/zoneinfo"}
}
