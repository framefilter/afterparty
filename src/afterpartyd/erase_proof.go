package main

import (
	"errors"
	"os"
	"path/filepath"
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

// resetPressFresh: nil, wenn die Reset-Taste in den letzten 5 Sekunden wirklich gedrückt wurde.
func resetPressFresh(now time.Time) error {
	dir := filepath.Join(runDir, "afterparty")
	if !ownedBy(dir, true) {
		return errors.New("the marker folder for the reset button is not root-only")
	}
	p := filepath.Join(dir, resetPressedName)
	fi, err := os.Lstat(p)
	if err != nil || !ownedBy(p, false) {
		return errors.New("no reset button press recorded by the speaker")
	}
	if age := now.Sub(fi.ModTime()); age > 5*time.Second || age < -2*time.Second {
		return errors.New("no reset button press on the speaker in the last 5 seconds")
	}
	return nil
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

// pressProof: nil = der Druck kam nachweislich vom Gerät (ohne Anforderung des Zielgeräts immer).
var pressProof = func(now time.Time) error {
	if hw.Erase == nil || !hw.Erase.PressProof {
		return nil
	}
	return resetPressFresh(now)
}
