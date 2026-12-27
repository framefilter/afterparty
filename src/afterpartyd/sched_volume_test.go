package main

import (
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

// alarmApp: Lautstärke 35, bevor etwas klingelt
func alarmApp(t *testing.T) *testApp {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.vol.SetVolume(35)
	return ta
}

func wantVol(t *testing.T, ta *testApp, when string, v int, state string) {
	t.Helper()
	if got, st := ta.vol.level(), ta.sch.State().State; got != v || st != state {
		t.Errorf("%s: Lautstärke %d (%s), erwartet %d (%s)", when, got, st, v, state)
	}
}

// Nach dem Ausblenden gilt wieder die Lautstärke von vorher, nicht 0: mit und ohne eigene Lautstärke des Weckers, auch
// wenn er währenddessen noch einmal ausgeschaltet wird.
func TestAlarmFadeRestoresVolume(t *testing.T) {
	for _, vol := range []int{0, 20} {
		for _, twice := range []bool{false, true} {
			t.Run(fmt.Sprintf("vol%d_twice_%v", vol, twice), func(t *testing.T) {
				ta, s := esphomeSetup(t, "")
				a := Alarm{ID: "a1", Time: "06:30", Enabled: true, Source: "tone", FadeOut: 1, Volume: vol}
				ta.st.Update(func(st *Settings) { st.Alarms = []Alarm{a} })
				ta.vol.SetVolume(35)
				ta.sch.ring(a, false)
				toggle(s, "alarm_a1", false)
				time.Sleep(500 * time.Millisecond)
				if twice {
					toggle(s, "alarm_a1", false)
				}
				time.Sleep(1500 * time.Millisecond) // auch ein zweites Ausblenden wäre jetzt zu Ende
				if v, st := ta.vol.level(), ta.sch.State().State; v != 35 || st != "idle" {
					t.Errorf("danach: Lautstärke %d, Wecker %s", v, st)
				}
			})
		}
	}
}

// Klingelt während des Ausblendens der nächste Wecker, wird er nicht mit leiser.
func TestAlarmFadeSparesNextAlarm(t *testing.T) {
	ta := alarmApp(t)
	ta.sch.ring(Alarm{ID: "a1", Source: "tone", FadeOut: 1, Volume: 20}, false)
	ta.sch.StopAlarm()
	time.Sleep(300 * time.Millisecond)
	ta.sch.ring(Alarm{ID: "b2", Source: "tone", Volume: 50}, false)
	time.Sleep(1200 * time.Millisecond)
	if v, id := ta.vol.level(), ta.sch.runningAlarm(); v != 50 || id != "b2" {
		t.Errorf("Wecker %q bei Lautstärke %d", id, v)
	}
}

// Der nächste Wecker beginnt, während der erste fast ausgeblendet ist: ohne eigene Lautstärke klingelt er mit der von
// vorher, nicht mit dem Rest; nach dem Stopp gilt sie in jedem Fall wieder.
func TestNextAlarmDuringFadeKeepsVolume(t *testing.T) {
	for own, rings := range map[int]int{0: 35, 50: 50} {
		ta := alarmApp(t)
		ta.sch.ring(Alarm{ID: "a1", Source: "tone", FadeOut: 1, Volume: 20}, false)
		ta.sch.StopAlarm()
		time.Sleep(800 * time.Millisecond)
		ta.sch.ring(Alarm{ID: "b2", Source: "tone", Volume: own}, false)
		time.Sleep(400 * time.Millisecond)
		wantVol(t, ta, "zweiter Wecker", rings, "ringing")
		ta.sch.StopAlarm()
		wantVol(t, ta, "nach dem Stopp", 35, "idle")
	}
}

// Schlummern während des Ausblendens gilt; danach ist die Lautstärke von vorher da, auch nach dem zweiten Klingeln.
func TestSnoozeRestoresVolume(t *testing.T) {
	ta := alarmApp(t)
	a := Alarm{ID: "a1", Source: "tone", FadeOut: 1, Volume: 60}
	ta.sch.ring(a, false)
	ta.sch.StopAlarm()
	time.Sleep(300 * time.Millisecond)
	ta.sch.Snooze()
	time.Sleep(time.Second)
	wantVol(t, ta, "schlummert", 35, "snoozed")
	a.FadeOut = 0
	ta.sch.ring(a, true)
	wantVol(t, ta, "klingelt wieder", 60, "ringing")
	ta.sch.StopAlarm()
	wantVol(t, ta, "gestoppt", 35, "idle")
}

// Nach Stopp oder Schlummern steigt nichts mehr an.
func TestRampEndsWithAlarm(t *testing.T) {
	for state, end := range map[string]func(*scheduler) bool{"idle": (*scheduler).StopAlarm, "snoozed": (*scheduler).Snooze} {
		ta := alarmApp(t)
		ta.sch.ring(Alarm{ID: "a1", Source: "tone", Volume: 60, RampSecs: 1}, false)
		time.Sleep(700 * time.Millisecond)
		end(ta.sch)
		time.Sleep(700 * time.Millisecond)
		wantVol(t, ta, "nach dem Anstieg", 35, state)
	}
}

// Der Schlummertimer blendet einen Wecker nicht mit aus und stellt danach nichts um.
func TestSleepTimerSparesAlarm(t *testing.T) {
	ta := alarmApp(t)
	done := make(chan struct{})
	go func() { ta.sch.sleepNow(); close(done) }()
	time.Sleep(1700 * time.Millisecond) // ein Schritt (30 s in 20 Schritten)
	if v := ta.vol.level(); v >= 35 {
		t.Fatalf("blendet nicht aus: %d", v)
	}
	ta.sch.ring(Alarm{ID: "a1", Source: "tone", Volume: 50}, false)
	<-done
	wantVol(t, ta, "Wecker nach dem Schlummertimer", 50, "ringing")
	ta.sch.StopAlarm()
	wantVol(t, ta, "gestoppt", 35, "idle")
}

// Meldet das Gerät kurz nach dem Zurückstellen noch die alte Lautstärke, gilt die nicht als die von vorher. War sie 0,
// wird es nach dem Wecker wieder 0.
func TestVolumeBefore(t *testing.T) {
	ta := alarmApp(t)
	c := ta.sch.vol
	c.set(c.take(), 1)
	c.restore()
	ta.vol.SetVolume(1) // die späte Meldung
	c.set(c.take(), 50)
	if c.restore(); ta.vol.level() != 35 {
		t.Errorf("nach später Meldung: %d", ta.vol.level())
	}
	ta = alarmApp(t)
	ta.vol.SetVolume(0)
	ta.sch.ring(Alarm{ID: "a1", Source: "tone", Volume: 60}, false)
	ta.sch.StopAlarm()
	wantVol(t, ta, "vorher 0", 0, "idle")
}

// Stopp und nächster Wecker im selben Augenblick: Trifft der Stopp den ersten, klingelt der zweite mit seiner Lautstärke;
// trifft er den zweiten, gilt wieder die von vorher.
func TestStopWhileNextAlarmRings(t *testing.T) {
	ta := alarmApp(t)
	hit := map[string]int{}
	for i := range 300 {
		ta.sch.ring(Alarm{ID: "a1", Source: "tone", FadeOut: 1, Volume: 20}, false)
		done := make(chan struct{})
		go func() { ta.sch.StopAlarm(); close(done) }()
		time.Sleep(time.Duration(i%10) * time.Microsecond)
		ta.sch.ring(Alarm{ID: "b2", Source: "tone", Volume: 50}, false)
		<-done
		st := ta.sch.State().State
		hit[st]++
		if v := ta.vol.level(); v != map[string]int{"ringing": 50, "idle": 35}[st] {
			t.Fatalf("Runde %d (%s): Lautstärke %d", i, st, v)
		}
	}
	ta.sch.ring(Alarm{ID: "b2", Source: "tone", Volume: 50}, false)
	time.Sleep(1200 * time.Millisecond) // kein Ausblenden aus den Runden wirkt nach
	wantVol(t, ta, "danach", 50, "ringing")
	t.Logf("%v", hit)
}

// Ein schlummernder Wecker, den man ausschaltet, unterbricht den Schlummertimer nicht.
func TestEndSnoozedKeepsSleepFade(t *testing.T) {
	ta := alarmApp(t)
	ta.sch.ring(Alarm{ID: "a1", Source: "tone", Volume: 60}, false)
	ta.sch.Snooze()
	gen := ta.sch.vol.take()
	ta.sch.StopAlarm()
	if !ta.sch.vol.set(gen, 10) {
		t.Error("Ausblenden abgebrochen")
	}
}

// deafVol: wie audio-ui, dessen Antwort erst kommt, wenn der Empfänger der Ereignisse frei ist
type deafVol struct {
	*fakeVol
	free chan struct{}
}

func (v *deafVol) SetVolume(n int) error {
	select {
	case <-v.free:
		return v.fakeVol.SetVolume(n)
	case <-time.After(2 * time.Second):
		return errors.New("no answer")
	}
}

// Stopp und Schlummern mit einer Taste am Lautsprecher stellen die Lautstärke zurück.
func TestButtonRestoresVolume(t *testing.T) {
	for action, state := range map[string]string{"alarm_stop": "idle", "alarm_snooze": "snoozed"} {
		ta := alarmApp(t)
		ta.st.Update(func(st *Settings) { st.Buttons = map[string]map[string]string{"play": {"short": action}} })
		ta.sch.ring(Alarm{ID: "a1", Source: "tone", Volume: 60}, false)
		dev := &deafVol{ta.vol, make(chan struct{})}
		ta.app.vol = dev
		buttonQueue(ta.app)([]any{"play", "short"})
		close(dev.free) // der Empfänger ist wieder frei
		for range 300 {
			if ta.vol.level() == 35 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		wantVol(t, ta, action, 35, state)
	}
}

// Gleich nach dem Start ist die Lautstärke noch unbekannt: Ausblenden darf dann nicht bei 0 enden.
func TestFadeWithVolumeUnknownAtStart(t *testing.T) {
	ta := alarmApp(t)
	dev := &lateVol{fakeVol: ta.vol}
	ta.app.vol = dev
	ta.sch.ring(Alarm{ID: "a1", Source: "tone", Volume: 60, FadeOut: 1}, true)
	dev.known.Store(true)
	ta.sch.StopAlarm()
	time.Sleep(1300 * time.Millisecond)
	wantVol(t, ta, "nach dem Ausblenden", 60, "idle")
}

type lateVol struct {
	*fakeVol
	known atomic.Bool
}

func (v *lateVol) Get() (int, bool, bool) {
	n, m, _ := v.fakeVol.Get()
	return n, m, v.known.Load()
}
