package main

import (
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"time"
)

// Tastenereignisse kommen auf dem Invoke über den WAMP-Router der Hersteller-Software (bonefish, Ports 9998/9999;
// er lauscht auf allen Adressen). Wer dort veröffentlichen kann, kann einen Tastendruck vortäuschen, auch das Halten
// der Reset-Taste ("Alle Einstellungen löschen") und den Druck, der das erste Passwort freigibt. Deshalb gilt ein
// solches Ereignis nur, wenn root-eigene Regeln belegen, dass nur Programme von root auf dem Gerät dort senden:
//
//   - aus dem Netz: die Kette AFTERPARTY hängt in INPUT und verwirft beide Ports (TARGET_FW_CLOSE);
//   - auf dem Gerät: OUTPUT lehnt Verbindungen zu beiden Ports über lo ab, außer von root (vendor_wamp_guard in
//     targets/invoke/target.sh). Alle WAMP-Teilnehmer der Hersteller-Software laufen als root (podium), von
//     Afterparty nur afterpartyd; die Dienste ohne root-Rechte (SENDSPIN_UID, MEDIA_UID ...) brauchen ihn nicht.
//
// Geprüft wird vor dem Countdown, vor dem Auslösen und vor dem Freigeben des ersten Passworts. Fehlt dem Kernel die
// Erweiterung owner (iptables meldet 2), bleibt nur der Schutz aus dem Netz; das steht einmal im Protokoll.

// wampOwnerRule: die Regel in OUTPUT je Port (gleicher Wortlaut wie in target.sh; TestWAMPGuardMatchesTarget).
func wampOwnerRule(port string) []string {
	return []string{"-o", "lo", "-p", "tcp", "--dport", port, "-m", "owner", "!", "--uid-owner", "0", "-j", "REJECT"}
}

var invokeWAMPPorts = []string{"9998", "9999"}

// guardExec: Exit-Status eines Programms (-1: nicht startbar). Tests ersetzen es.
var guardExec = func(args ...string) int {
	err := exec.Command(args[0], args[1:]...).Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ee):
		return ee.ExitCode()
	}
	return -1
}

// iptablesCheck: "iptables -C ..."; Status 4 (xtables-Sperre, ein gleichzeitiger Lauf des Hooks) wird wiederholt.
func iptablesCheck(args ...string) int {
	st := 0
	for i := 0; i < 3; i++ {
		if st = guardExec(append([]string{"iptables", "-C"}, args...)...); st != 4 {
			return st
		}
		time.Sleep(200 * time.Millisecond)
	}
	return st
}

var ownerMissingOnce sync.Once

func invokeButtonGuard() error {
	if iptablesCheck("INPUT", "-j", "AFTERPARTY") != 0 {
		return errors.New("the firewall is off, so the vendor's button channel is open to the network")
	}
	for _, p := range invokeWAMPPorts {
		if iptablesCheck("AFTERPARTY", "-p", "tcp", "--dport", p, "-j", "DROP") != 0 {
			return fmt.Errorf("port %s of the vendor's button channel is open to the network", p)
		}
		switch iptablesCheck(append([]string{"OUTPUT"}, wampOwnerRule(p)...)...) {
		case 0:
		case 2:
			ownerMissingOnce.Do(func() {
				logf("Buttons: this kernel has no iptables owner match; the vendor's button channel is closed to the network only")
			})
		default:
			return fmt.Errorf("port %s of the vendor's button channel is open to every local user (rule not set yet)", p)
		}
	}
	return nil
}

// buttonGuard: nil = Tastenereignisse sind vertrauenswürdig (ohne Prüfung des Zielgeräts immer).
var buttonGuard = func() error {
	if hw.Erase == nil || hw.Erase.ButtonGuard == nil {
		return nil
	}
	return hw.Erase.ButtonGuard()
}
