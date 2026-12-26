package main

import (
	"slices"
	"testing"
	"time"
)

// Spotify und AirPlay kündigen sich unter dem Namen des Systems an ("podium" auf jedem Lautsprecher) und suchen ihre
// Adresse nur beim Start: erst auf eine Adresse warten, dann mit eigenem Namen starten.
func TestOwnHost(t *testing.T) {
	n := 0
	var host string
	var prog []string
	err := startNamed([]string{"afterpartyd", "-own-host", "librespot", "--name", "x"}, "02:00:00:00:00:A1", time.Millisecond,
		func() []string {
			if n++; n < 4 {
				return nil
			}
			return []string{"192.0.2.1"}
		}, func(h string, p []string) error {
			if n != 4 {
				t.Errorf("gestartet nach %d Blicken", n)
			}
			host, prog = h, p
			return nil
		})
	if err != nil || host != "afterparty-0000a1" || !slices.Equal(prog, []string{"librespot", "--name", "x"}) {
		t.Fatal(err, host, prog)
	}
	if startNamed([]string{"afterpartyd", "-own-host"}, "", 0, nil, nil) == nil {
		t.Fatal("ohne Programm angenommen")
	}
}
