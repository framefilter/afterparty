package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Der Hook misst seine Pausen an der Laufzeit seit dem Einschalten, nicht an der Uhr: die Wartezeit ebenso.
func TestServiceWaitFollowsUptime(t *testing.T) {
	oldRun, oldSvc := runDir, servicesDir
	runDir, servicesDir = t.TempDir(), t.TempDir()
	defer func() { runDir, servicesDir = oldRun, oldSvc }()
	const name = "x"
	if err := os.WriteFile(filepath.Join(servicesDir, name+".sh"), []byte("#!/bin/sh\n# title: X\n# group: core\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "afterparty-svc-"+name+".state"), []byte("4 160 0 7\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	up := filepath.Join(runDir, "uptime")
	for _, c := range []struct {
		uptime string
		want   int
	}{{"100.90 5.00\n", 60}, {"160.00 5.00\n", 0}, {"", 0}} {
		if err := os.WriteFile(up, []byte(c.uptime), 0o600); err != nil {
			t.Fatal(err)
		}
		if s := serviceStatus(&shellConfig{}, up)[0]; s.Waiting != c.want || s.Fails != 4 || s.Restarts != 7 {
			t.Errorf("uptime %q: waiting %d, fails %d, restarts %d", c.uptime, s.Waiting, s.Fails, s.Restarts)
		}
	}
}
