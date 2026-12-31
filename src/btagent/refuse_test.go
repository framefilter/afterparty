package main

import (
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// Window closed: nobody pairs, and no service opens for a device that is not paired. Open window, a speaker we are pairing
// with ourselves, and paired phones work.
func TestPairingOnlyWhileTheWindowIsOpen(t *testing.T) {
	p, _ := pairSetup(t)
	oldW, oldP, oldT := pw, isPaired, trust
	trust = func(dbus.ObjectPath) {}
	paired := false
	pw, isPaired = p, func(dbus.ObjectPath) bool { return paired }
	t.Cleanup(func() { pw, isPaired, trust, sinks.busy, sinks.pairing = oldW, oldP, oldT, "", "" })
	d := devPath("02:00:00:00:00:01")
	asks := func() map[string]bool {
		_, pin := agent{}.RequestPinCode(d)
		_, key := agent{}.RequestPasskey(d)
		return map[string]bool{"pin": pin == nil, "passkey": key == nil, "confirm": agent{}.RequestConfirmation(d, 1) == nil,
			"authorize": agent{}.RequestAuthorization(d) == nil, "service": agent{}.AuthorizeService(d, uuidA2DPSink) == nil}
	}
	all := func(when string, want bool, only ...string) {
		t.Helper()
		got := asks()
		if len(only) > 0 {
			got = map[string]bool{only[0]: got[only[0]]}
		}
		for k, ok := range got {
			if ok != want {
				t.Errorf("%s: %s %v", when, k, ok)
			}
		}
	}
	all("closed", false)
	p.toggle(time.Minute)
	all("open", true)
	p.toggle(time.Minute)
	all("closed again", false)
	paired = true
	all("paired phone", true, "service")
	all("paired phone pairs again", false, "confirm")
	paired, sinks.busy = false, "02:00:00:00:00:01"
	all("only reconnecting", false)
	sinks.pairing = "02:00:00:00:00:01"
	all("our own pairing", true)
	sinks.pairing = "02:00:00:00:00:02"
	all("pairing with another one", false)
}
