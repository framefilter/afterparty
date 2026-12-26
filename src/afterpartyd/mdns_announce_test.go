package main

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Start vor dem WLAN: erst mit einer Adresse anmelden, nach einem Wechsel neu, nach einem Fehler noch einmal.
func TestAnnounceFollowsAddress(t *testing.T) {
	var mu sync.Mutex
	var ips, got []string
	fail := false
	set := func(f bool, a ...string) { mu.Lock(); defer mu.Unlock(); ips, fail = a, f }
	reg := func(a []string) (func(), error) {
		mu.Lock()
		defer mu.Unlock()
		if fail {
			return nil, errors.New("no")
		}
		s := strings.Join(a, ",")
		got = append(got, "+"+s)
		return func() { mu.Lock(); defer mu.Unlock(); got = append(got, "-"+s) }, nil
	}
	wait := func(want ...string) {
		t.Helper()
		for range 200 {
			mu.Lock()
			ok := slices.Equal(got, want)
			mu.Unlock()
			if ok {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("got %v, want %v", got, want)
	}
	stop := keepAnnounced(time.Millisecond, func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(ips) }, reg)
	time.Sleep(20 * time.Millisecond)
	wait()
	set(true, "192.0.2.1")
	time.Sleep(20 * time.Millisecond)
	wait()
	set(false, "192.0.2.1")
	time.Sleep(20 * time.Millisecond)
	wait("+192.0.2.1")
	set(false, "192.0.2.2")
	wait("+192.0.2.1", "-192.0.2.1", "+192.0.2.2")
	stop()
	stop()
	wait("+192.0.2.1", "-192.0.2.1", "+192.0.2.2", "-192.0.2.2")
}

// Harmans System nennt jeder Lautsprecher "podium": angekündigt wird ein eigener Name, derselbe wie der des
// ESPHome-Geräts (Home Assistant liest ihn aus dem Rechnernamen).
func TestAnnouncedHostIsOwn(t *testing.T) {
	a, b := announceHost("0200000000a1"), announceHost("02:00:00:00:00:B2")
	if a != "afterparty-0000a1" || b != "afterparty-0000b2" {
		t.Fatal(a, b)
	}
	if n := (&esphomeSvc{mac: "02:00:00:00:00:B2"}).node(); !strings.EqualFold(n, b) {
		t.Fatalf("node %s, host %s", n, b)
	}
}
