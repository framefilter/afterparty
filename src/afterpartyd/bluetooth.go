package main

// Bluetooth ein/aus (SERVICE_BLUETOOTH, Schalter in Home Assistant und in der Weboberfläche) und die Rückmeldung des
// Kopplungsfensters wie in der Hersteller-Software. Aus heißt: Dienste gestoppt, Funk gesperrt (targets/*/target.sh),
// nach einem Neustart wird der Treiber gar nicht erst geladen; der Bluetooth-Knopf tut dann nichts (btagent läuft
// nicht). Den langen Druck wertet die Hersteller-Software nur für Fehlerberichte aus (FORK_NOTES.md).

import (
	"os"
	"path/filepath"
)

// setServiceGroup schaltet eine Dienstgruppe, speichert das in der Konfiguration und weckt den Hook, der die Dienste
// sofort abgleicht (Weboberfläche und Home Assistant).
func (a *app) setServiceGroup(group string, on bool) error {
	if group == "bluetooth" && !on && orZero(a.btFn).Open {
		// Fenster zuerst schließen; der Ring stoppt auch, falls btagent vorher beendet wird
		logErr("Bluetooth pairing", a.Pair(pairClose))
		a.led.Off()
	}
	if err := setGroup(a.cfg, group, on); err != nil {
		return err
	}
	logf("Service group %s %s", group, map[bool]string{true: "on", false: "off"}[on])
	a.emit("settings", nil)
	if a.wakeHook != nil {
		a.wakeHook()
	} else {
		signalHook()
	}
	return nil
}

// bluetoothGroup: gibt es Bluetooth-Dienste, und sind sie eingeschaltet?
func (a *app) bluetoothGroup() (exists, on bool) {
	for _, g := range serviceGroups(a.cfg) {
		if g.Group == "bluetooth" {
			return true, g.Enabled
		}
	}
	return false, false
}

// cue: Rückmeldung des Kopplungsfensters (btagent über den lokalen Bus): Ring-Muster und, wo das Zielgerät einen hat,
// der Ton der Hersteller-Software. "bt_closed" (Ablauf) schaltet den Ring still aus, "bt_cancelled" (zweiter Druck)
// mit Ton.
func (a *app) cue(name string, repeat bool) {
	switch name {
	case "bt_closed":
		a.led.Off()
		return
	case "bt_cancelled":
		a.led.Off()
	default:
		a.led.Animate(name, repeat)
	}
	f := hw.Cues[name]
	if f == "" {
		return
	}
	if a.playCue != nil {
		a.playCue(f)
		return
	}
	if _, err := os.Stat(f); err == nil && a.ann != nil {
		logErr("Bluetooth sound", a.ann.Play(announceReq{file: f, Name: filepath.Base(f)}))
	}
}
