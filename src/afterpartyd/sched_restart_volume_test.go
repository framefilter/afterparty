package main

import (
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func waitLevel(t *testing.T, ta *testApp, want int, what string) {
	t.Helper()
	for i := 0; i < 100 && ta.vol.level() != want; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if v := ta.vol.level(); v != want {
		t.Fatalf("%s: %d %%, erwartet %d", what, v, want)
	}
}

// Neustart mitten im Ausblenden: der Wecker gilt als gestoppt, die Lautstärke von vorher kommt zurück.
func TestRestartDuringFade(t *testing.T) {
	ta := startApp(t, "06:29:30")
	ta.vol.SetVolume(33)
	addAlarm(ta, Alarm{ID: "a", Name: "A", Time: "06:30", Enabled: true, Source: "tone", Volume: 60, FadeOut: 60})
	ta.at("2026-10-01 06:30:00")
	ta.sch.tick()
	ta.sch.StopAlarm()
	r := restartApp(t, ta.st.path, ta.now)
	r.vol.SetVolume(7) // so weit war das Ausblenden
	sleeping := r.sch.vol.load()
	r.sch.restoreAlarms()
	r.sch.finishVolume(sleeping)
	r.sch.tick()
	if st := r.sch.State(); st.Active {
		t.Fatalf("der gestoppte Wecker läuft wieder: %+v", st)
	}
	waitLevel(t, r, 33, "nach dem Neustart")
	if _, err := os.Stat(r.sch.vol.file); err == nil {
		t.Fatal("gemerkte Lautstärke bleibt liegen")
	}
}

// Neustart, während er klingelt: er klingelt weiter, und erst sein Ende stellt die Lautstärke zurück.
func TestRestartWhileRingingKeepsVolume(t *testing.T) {
	ta := startApp(t, "06:29:30")
	ta.vol.SetVolume(33)
	addAlarm(ta, Alarm{ID: "a", Name: "A", Time: "06:30", Enabled: true, Source: "tone", Volume: 60})
	ta.at("2026-10-01 06:30:00")
	ta.sch.tick()
	r := restartApp(t, ta.st.path, ta.now)
	r.vol.SetVolume(60)
	sleeping := r.sch.vol.load()
	r.sch.restoreAlarms()
	r.sch.finishVolume(sleeping)
	if r.vol.level() != 60 || r.sch.State().State != "ringing" {
		t.Fatalf("%d %% %+v", r.vol.level(), r.sch.State())
	}
	r.sch.StopAlarm()
	waitLevel(t, r, 33, "nach dem Stopp")
}

func TestRestartDuringSleepFade(t *testing.T) {
	ta := startApp(t, "22:00:00")
	ta.vol.SetVolume(40)
	ta.sch.vol.takeSleep()
	r := restartApp(t, ta.st.path, ta.now)
	r.vol.SetVolume(3)
	r.src.Update("tidal", "playing", nil)
	defer func(d time.Duration) { busWait = d }(busWait)
	busWait = 0
	sleeping := r.sch.vol.load()
	r.sch.restoreAlarms()
	r.sch.finishVolume(sleeping)
	if !sleeping || !r.mix.Muted("tidal") {
		t.Fatal("der Schlummertimer wurde nicht zu Ende geführt")
	}
	waitLevel(t, r, 40, "nach dem Schlummertimer")
}

// Ein zweiter Wecker löscht den schlummernden nicht, auch nicht über einen Neustart.
func TestSnoozedAlarmSurvivesAnother(t *testing.T) {
	ta := startApp(t, "06:29:30")
	addAlarm(ta, Alarm{ID: "a", Name: "A", Time: "06:30", Enabled: true, Source: "tone", Snooze: 10})
	addAlarm(ta, Alarm{ID: "b", Name: "B", Time: "06:35", Enabled: true, Source: "tone", Snooze: 3})
	step := func(x *testApp, at, name, state string) {
		t.Helper()
		x.at("2026-10-01 " + at)
		x.sch.tick()
		if st := x.sch.State(); st.Name != name || st.State != state {
			t.Fatalf("%s: %+v, erwartet %s %s", at, st, name, state)
		}
	}
	step(ta, "06:30:00", "A", "ringing")
	ta.sch.Snooze() // bis 06:40
	step(ta, "06:35:00", "B", "ringing")
	r := restartApp(t, ta.st.path, ta.now)
	r.at("2026-10-01 06:35:20")
	r.sch.restoreAlarms()
	step(r, "06:35:30", "B", "ringing")
	r.sch.Snooze() // bis 06:38:30, vor A
	step(r, "06:36:00", "B", "snoozed")
	step(r, "06:38:31", "B", "ringing")
	r.sch.StopAlarm()
	step(r, "06:39:00", "A", "snoozed")
	step(r, "06:40:01", "A", "ringing")
	r.sch.StopAlarm()
	if st := r.sch.State(); st.Active {
		t.Fatalf("%+v", st)
	}
	r.sch.dropParked("x")
}

// Stromausfall beim Schlummern oder Klingeln, die Uhr kommt erst nach dem Start: Stunden später klingelt nichts mehr nach,
// wenige Minuten später schon.
func TestAlarmsAfterPowerCutWithoutClock(t *testing.T) {
	for at, want := range map[string]string{"18:00:00": "idle", "06:46:00": "ringing"} {
		for _, snoozed := range []bool{true, false} {
			ta := startApp(t, "06:29:30")
			addAlarm(ta, Alarm{ID: "a", Name: "A", Time: "06:30", Enabled: true, Source: "tone", Snooze: 9})
			addAlarm(ta, Alarm{ID: "b", Name: "B", Time: "06:37", Enabled: true, Source: "tone", Snooze: 9})
			ta.at("2026-10-01 06:30:00")
			ta.sch.tick()
			ta.sch.Snooze()
			ta.at("2026-10-01 06:37:00")
			ta.sch.tick()
			if snoozed {
				ta.sch.Snooze()
			}
			r := restartApp(t, ta.st.path, ta.now)
			r.at("1970-01-01 01:00:30")
			r.sch.restoreAlarms()
			r.sch.tick()
			if r.sch.State().State == "ringing" {
				t.Fatal("klingelt ohne Uhr")
			}
			r.at("2026-10-01 " + at)
			for range 3 {
				r.sch.tick()
			}
			if st := r.sch.State(); st.State != want {
				t.Fatalf("%s, schlummert %v: %+v", at, snoozed, st)
			}
		}
	}
}

type refusingVol struct {
	*fakeVol
	up *atomic.Bool
}

func (v refusingVol) SetVolume(n int) error {
	if !v.up.Load() {
		return errors.New("zu")
	}
	return v.fakeVol.SetVolume(n)
}

// Gestoppt, bevor der Lautstärke-Dienst antwortet: die von vorher kommt, sobald er da ist.
func TestVolumeBackWhenServiceIsLate(t *testing.T) {
	defer func(d time.Duration) { volRetry = d }(volRetry)
	volRetry = 10 * time.Millisecond
	ta := startApp(t, "06:29:30")
	up := &atomic.Bool{}
	ta.app.vol = refusingVol{ta.vol, up}
	c := ta.sch.vol
	c.base, c.held = 20, true
	c.restore()
	if ta.vol.level() != 30 {
		t.Fatal("schon gesetzt")
	}
	up.Store(true)
	waitLevel(t, ta, 20, "Dienst wieder da")
}

// Ein schlummernder Wecker, der nur wartete, weil ein anderer lange klingelte, kommt danach noch.
func TestSnoozedWaitsForLongAlarm(t *testing.T) {
	ta := startApp(t, "06:29:30")
	addAlarm(ta, Alarm{ID: "a", Name: "A", Time: "06:30", Enabled: true, Source: "tone", Snooze: 5})
	addAlarm(ta, Alarm{ID: "b", Name: "B", Time: "06:34", Enabled: true, Source: "tone", MaxMins: 30})
	for _, at := range []string{"06:30:00", "06:34:00", "07:04:30", "07:04:31"} {
		ta.at("2026-10-01 " + at)
		ta.sch.tick()
		if at == "06:30:00" {
			ta.sch.Snooze()
		}
	}
	if st := ta.sch.State(); st.Name != "A" || st.State != "ringing" {
		t.Fatalf("%+v", st)
	}
}

// Kurzer Stromausfall spät im langen Klingeln: er klingelt weiter, wie nach einem Neustart mit richtiger Uhr.
func TestLongRingingAfterPowerCut(t *testing.T) {
	ta := startApp(t, "06:29:30")
	addAlarm(ta, Alarm{ID: "a", Name: "A", Time: "06:30", Enabled: true, Source: "tone", MaxMins: 30})
	ta.at("2026-10-01 06:30:00")
	ta.sch.tick()
	r := restartApp(t, ta.st.path, ta.now)
	r.at("1970-01-01 01:00:30")
	r.sch.restoreAlarms()
	r.at("2026-10-01 06:45:00")
	r.sch.tick()
	if st := r.sch.State(); st.State != "ringing" {
		t.Fatalf("%+v", st)
	}
}
