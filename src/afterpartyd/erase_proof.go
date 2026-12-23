package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Tastenereignisse kommen auf dem Invoke über den WAMP-Router der Hersteller-Software (bonefish, 9998/9999). Aus dem
// Netz verwirft die Firewall beide Ports, auf dem Gerät aber kann jedes Programm dort veröffentlichen, auch eines
// ohne root-Rechte: Der Kernel des Invoke (3.8) hat die iptables-Erweiterung owner nicht (weder eingebaut noch als
// Modul), Eingabegeräte gibt es keine. Ein Tastendruck über WAMP beweist also nicht, dass jemand vor dem Lautsprecher
// steht.
//
// Was es beweist: der kurze Druck der Reset-Taste. Ihn meldet die MCU an mcu-interface (root), und das ruft
// /usr/sbin/factory-reset auf; darüber liegt die Sperre aus targets/invoke/target.sh (vendor_reset_off). Sie schreibt
// die Zeit in runDir/afterparty/reset-pressed, ein Verzeichnis nur für root (0700): Ein Programm ohne root-Rechte
// kann die Sperre zwar aufrufen, die Datei aber nicht schreiben. Sonst ruft factory-reset nur factory-test (läuft nur
// im Werkstestmodus) und der OTA-Dienst von Harman (aus der Cloud, deren Server gesperrt sind).
//
// Diesen Beweis verlangen das Auslösen von "Alle Einstellungen löschen" mit der Taste (nach dem Countdown einmal kurz
// drücken) und das Freigeben des ersten Web-Passworts.

const resetPressedName = "reset-pressed"

// proofUID: Besitzer von Verzeichnis und Datei (root; Tests setzen den eigenen).
var proofUID = uint32(0)

// takeResetPress: den Beweis eines echten Drucks einmal verbrauchen. Die Datei wird im Verzeichnis nur für root
// atomar umbenannt und gelöscht, bevor ihre Zeit zählt: Ein Druck zählt höchstens einmal, auch wenn er am Ende
// ignoriert wird. Ergebnis: Zeit des Drucks; Fehler, wenn keiner da, er nicht von root oder älter als 5 Sekunden ist.
func takeResetPress(now time.Time) (time.Time, error) {
	dir := filepath.Join(runDir, "afterparty")
	if !ownedBy(dir, true) {
		return time.Time{}, errors.New("the marker folder for the reset button is not root-only")
	}
	p, used := filepath.Join(dir, resetPressedName), filepath.Join(dir, resetPressedName+".used")
	if err := os.Rename(p, used); err != nil {
		return time.Time{}, errors.New("no reset button press recorded by the speaker")
	}
	defer os.Remove(used)
	fi, err := os.Lstat(used)
	if err != nil || !ownedBy(used, false) {
		return time.Time{}, errors.New("no reset button press recorded by the speaker")
	}
	at := fi.ModTime()
	if age := now.Sub(at); age > 5*time.Second || age < -2*time.Second {
		return time.Time{}, errors.New("no reset button press on the speaker in the last 5 seconds")
	}
	return at, nil
}

// ownedBy: gehört p proofUID, ist es ein Verzeichnis (dir) oder eine Datei, und können andere es nicht ändern?
func ownedBy(p string, dir bool) bool {
	fi, err := os.Lstat(p)
	if err != nil || fi.IsDir() != dir || (!dir && !fi.Mode().IsRegular()) {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != proofUID {
		return false
	}
	if dir {
		return fi.Mode().Perm()&0o077 == 0
	}
	return fi.Mode().Perm()&0o022 == 0
}

// pressProof: Beweis für einen kurzen Druck der Reset-Taste, einmal je Ereignis geholt (onButton). ok=false: kein
// Beweis. Ohne Anforderung des Zielgeräts gilt jeder Druck, mit der Zeit now.
type pressProof struct {
	at  time.Time
	err error
}

func (p pressProof) ok() bool { return p.err == nil && !p.at.IsZero() }

// takePress holt den Beweis für ein Tastenereignis (nur die kurze Reset-Taste hat einen).
var takePress = func(name string, now time.Time) pressProof {
	switch {
	case hw.Erase == nil || !hw.Erase.PressProof:
		return pressProof{at: now}
	case hw.Erase.HoldButton == "" || name != strings.TrimSuffix(hw.Erase.HoldButton, "-long"):
		return pressProof{err: errors.New("only a short press of the reset button is proven")}
	}
	at, err := takeResetPress(now)
	return pressProof{at: at, err: err}
}
