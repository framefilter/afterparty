package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseWindow(t *testing.T) {
	for s, ok := range map[string]bool{"": true, "02:00-05:00": true, "23:30-01:00": true, "2:00-05:00": true,
		"02:00": false, "02:00-02:00": false, "24:00-01:00": false, "02:0-03:00": false, "a-b": false} {
		if _, _, err := parseWindow(s); (err == nil) != ok {
			t.Errorf("%q: %v", s, err)
		}
	}
}

// Fenster 02:00-05:00 mit Verschiebung; über Mitternacht gehört die Zeit nach 0 Uhr zur Nacht des Vortags.
func TestInWindow(t *testing.T) {
	at := func(s string) time.Time { v, _ := time.Parse("2006-01-02 15:04", s); return v }
	for _, c := range []struct {
		now      string
		from, to int
		off      time.Duration
		in       bool
		night    string
	}{
		{"2026-03-10 02:10", 120, 300, 20 * time.Minute, false, "2026-03-10"},
		{"2026-03-10 02:30", 120, 300, 20 * time.Minute, true, "2026-03-10"},
		{"2026-03-10 05:00", 120, 300, 0, false, "2026-03-10"},
		{"2026-03-10 01:59", 120, 300, 0, false, "2026-03-10"},
		{"2026-03-11 00:30", 23 * 60, 60, 0, true, "2026-03-10"},
		{"2026-03-10 23:10", 23 * 60, 60, 0, true, "2026-03-10"},
	} {
		in, night := inWindow(at(c.now), c.from, c.to, c.off)
		if in != c.in || night != c.night {
			t.Errorf("%s: %v %s, erwartet %v %s", c.now, in, night, c.in, c.night)
		}
	}
}

func autoSetup(t *testing.T) (*testApp, *updater, *int) {
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
	os.WriteFile(filepath.Join(dataDir, "VERSION"), []byte("v1.0.4\n"), 0o644)
	ta := newTestApp(t, "2026-03-10 03:00:00")
	ta.clkFn = func() clockStatus { return clockStatus{Synced: true} }
	ta.st.Update(func(s *Settings) { s.Update.Auto = true })
	ta.cfg.Set(map[string]string{"UPDATE_CHECK": "off"}) // Prüfungen im Test ohne Netz
	u := newUpdater(ta.app)
	u.rnd = func(max time.Duration) time.Duration { return 0 }
	n := 0
	u.install = func() error { n++; return nil }
	u.offer = updateInfo{Available: true, Latest: "v1.0.5", Current: "v1.0.4"}
	return ta, u, &n
}

// Plan: erste Prüfung 5 Minuten nach dem Start, danach 24 Stunden plus Zufall.
func TestUpdateSchedule(t *testing.T) {
	ta, u, _ := autoSetup(t)
	if d := u.next.Sub(ta.clock()); d != updateFirstCheck {
		t.Fatalf("erste Prüfung nach %s", d)
	}
	u.rnd = func(max time.Duration) time.Duration {
		if max != updateJitter {
			t.Errorf("Zufall bis %s", max)
		}
		return 17 * time.Minute
	}
	u.check(true) // die geplante Prüfung
	if d := u.next.Sub(ta.clock()); d != 24*time.Hour+17*time.Minute {
		t.Fatalf("nächste Prüfung nach %s", d)
	}
}

// Nachts: nur eingeschaltet, im Fenster, einmal je Nacht, nicht während etwas spielt.
func TestAutoInstallOncePerNightWhenIdle(t *testing.T) {
	ta, u, n := autoSetup(t)
	ta.src.Update("radio", "playing", nil)
	u.autoTick(ta.sch.Now())
	if *n != 0 {
		t.Fatal("installiert, während das Radio spielt")
	}
	ta.src.Update("radio", "idle", nil)
	u.autoTick(ta.sch.Now())
	u.autoTick(ta.sch.Now())
	if *n != 1 {
		t.Fatalf("%d Installationen in einer Nacht", *n)
	}
	ta.st.Update(func(s *Settings) { s.Update.Auto = false })
	u.night = ""
	u.autoTick(ta.sch.Now())
	if *n != 1 {
		t.Fatal("ausgeschaltet und doch installiert")
	}
}

func TestAutoInstallOutsideWindow(t *testing.T) {
	ta, u, n := autoSetup(t)
	ta.st.Update(func(s *Settings) { s.Update.AutoWindow = "04:00-05:00" })
	u.autoTick(ta.sch.Now())
	if *n != 0 {
		t.Fatal("außerhalb des Fensters installiert")
	}
}

// Uhr noch nicht bestätigt (nach einem Neustart des Dienstes misst er sie erst; die erste Messung kann scheitern):
// warten und später in der Nacht installieren, nicht die ganze Nacht auslassen.
func TestAutoInstallWaitsForClock(t *testing.T) {
	ta, u, n := autoSetup(t)
	ta.clkFn = func() clockStatus { return clockStatus{} }
	u.autoTick(ta.sch.Now())
	if *n != 0 || !strings.Contains(u.Status(), "waiting for the clock") || u.night != "" {
		t.Fatalf("ohne bestätigte Uhr: %d Installationen, Status %q, Nacht %q", *n, u.Status(), u.night)
	}
	ta.clkFn = func() clockStatus { return clockStatus{Synced: true} }
	u.autoTick(ta.sch.Now())
	if *n != 1 {
		t.Fatalf("nach bestätigter Uhr: %d Installationen", *n)
	}
}

// Zurückgefallene Version oder Update für die Hersteller-Software: diese Nacht nicht, mit Grund.
func TestAutoInstallSkips(t *testing.T) {
	for name, setup := range map[string]func(*testApp, *updater){
		"rolled back": func(*testApp, *updater) {
			os.WriteFile(filepath.Join(dataDir, "update-heldback"), []byte("v1.0.5\n"), 0o644)
		},
		"manual install": func(_ *testApp, u *updater) { u.manualOnly = "v1.0.5" },
	} {
		ta, u, n := autoSetup(t)
		setup(ta, u)
		u.autoTick(ta.sch.Now())
		if *n != 0 || !strings.Contains(u.Status(), name) || u.night != "2026-03-10" {
			t.Errorf("%s: %d Installationen, Status %q, Nacht %q", name, *n, u.Status(), u.night)
		}
	}
}

// Ein Update, das die Hersteller-Software neu startet, setzt die nächtliche Installation nicht in Kraft.
func TestAutoRefusesVendorFiles(t *testing.T) {
	old := hw
	hw = targets["invoke"]
	t.Cleanup(func() { hw = old })
	_, u, _ := autoSetup(t)
	stage := t.TempDir()
	if err := u.autoRefuses(stage, "v1.0.5"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(stage, "podium.conf"), []byte("x"), 0o644)
	if err := u.autoRefuses(stage, "v1.0.5"); err == nil || u.manualOnly != "v1.0.5" {
		t.Fatalf("%v %q", err, u.manualOnly)
	}
}

// Nach dem Neustart: einmal "installed" oder "rolled back" melden.
func TestUpdateStartupStatus(t *testing.T) {
	_, u, _ := autoSetup(t)
	if s := u.startupStatus(); s != "" {
		t.Fatalf("erster Start: %q", s)
	}
	os.WriteFile(filepath.Join(dataDir, "VERSION"), []byte("v1.0.5\n"), 0o644)
	if s := u.startupStatus(); s != "installed v1.0.5" {
		t.Fatalf("nach Update: %q", s)
	}
	if s := u.startupStatus(); s != "" {
		t.Fatalf("zweimal gemeldet: %q", s)
	}
	os.WriteFile(filepath.Join(dataDir, "VERSION"), []byte("v1.0.4\n"), 0o644)
	os.WriteFile(filepath.Join(dataDir, "update-rolledback"), []byte("1800000000 service sendspin failed\n"), 0o644)
	os.WriteFile(filepath.Join(dataDir, "update-heldback"), []byte("v1.0.5\n"), 0o644)
	if s := u.startupStatus(); s != "rolled back from v1.0.5 to v1.0.4: service sendspin failed" {
		t.Fatalf("nach Rückfall: %q", s)
	}
}

// Nachts nie kurz vor einem Wecker (samt Sonnenaufgang) und nie, während ein Timer läuft; danach noch in derselben Nacht.
func TestAutoInstallAroundAlarmsAndTimers(t *testing.T) {
	ta, u, n := autoSetup(t) // 03:00, Tuesday
	try := func(what string, want int) {
		t.Helper()
		*n, u.night = 0, ""
		u.autoTick(ta.sch.Now())
		if *n != want {
			t.Errorf("%s: %d installs, want %d", what, *n, want)
		}
	}
	alarm := func(al Alarm) { ta.st.Update(func(s *Settings) { s.Alarms = []Alarm{al} }) }
	alarm(Alarm{ID: "a", Time: "03:20", Enabled: true})
	try("alarm in 20 minutes", 0)
	alarm(Alarm{ID: "a", Time: "03:20"})
	try("the same one switched off", 1)
	alarm(Alarm{ID: "a", Time: "03:45", Enabled: true})
	try("alarm in 45 minutes", 1)
	alarm(Alarm{ID: "a", Time: "03:45", Enabled: true, Sunrise: 30})
	try("alarm in 45 minutes, its light in 15", 0)
	ta.st.Update(func(s *Settings) { s.Alarms = nil })
	tm := ta.sch.AddTimer("tea", 300)
	try("timer running", 0)
	ta.sch.CancelTimer(tm.ID)
	try("timer cancelled", 1)
}

// Während des Ladens dazugekommen: verschoben, nicht gescheitert, und die Nacht ist nicht verbraucht.
func TestAutoInstallLooksAgainBeforeApplying(t *testing.T) {
	ta, u, _ := autoSetup(t)
	u.autoTick(ta.sch.Now())
	stage := t.TempDir()
	if err := u.autoRefuses(stage, "v1.0.5"); err != nil {
		t.Fatalf("nothing in the way: %v", err)
	}
	ta.sch.AddTimer("tea", 300)
	var later errPostponed
	if err := u.autoRefuses(stage, "v1.0.5"); !errors.As(err, &later) {
		t.Fatalf("timer started meanwhile: %v", err)
	}
	u.postpone("v1.0.5", string(later))
	if u.night != "" || !strings.Contains(u.Status(), "waiting: a timer") {
		t.Errorf("night %q, status %q", u.night, u.Status())
	}
}

// apply-update.sh gives up before it restarts anything: not busy for ever, no leftovers.
func TestApplyGaveUp(t *testing.T) {
	_, u, _ := autoSetup(t)
	stage := filepath.Join(dataDir, ".stage-web")
	os.MkdirAll(stage, 0o755)
	setUpdateMsg(true, "installing", "")
	cmd := exec.Command("sh", "-c", "exit 1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	u.a.updates = u
	u.a.applyEnded(cmd, stage, "v1.0.5")
	if _, err := os.Stat(stage); err == nil || u.a.updateStatus().Busy || !strings.Contains(u.Status(), "failed") {
		t.Errorf("stage %v, busy %v, status %q", err, u.a.updateStatus().Busy, u.Status())
	}
	setUpdateMsg(false, "", "")
}
