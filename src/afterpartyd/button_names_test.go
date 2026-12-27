package main

import (
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// What a speaker really sends for its mic button and the top: "micmute" and "action" with the value 0.
func TestSpeakerButtonNames(t *testing.T) {
	for in, want := range map[[2]string][2]string{
		{"micmute", "0"}: {"mic", "short"}, {"action", "0"}: {"play", "short"}, {"action-long", "0"}: {"play", "long"},
		{"mic", "double"}: {"mic", "double"}, {"bluetooth", "0"}: {"bluetooth", "short"}, {"reset", "short"}: {"reset", "short"},
	} {
		if n, v := pressed(in[0], in[1]); n != want[0] || v != want[1] {
			t.Errorf("%v: %s/%s, want %v", in, n, v, want)
		}
	}
}

// fakeVendorMic stands in for the vendor software's own mute.
func fakeVendorMic(t *testing.T, ta *testApp, saved, live func() (bool, error)) {
	old, wait := hw, micFollowWait
	hw.vendorMic, micFollowWait = &vendorMicSpec{saved: saved, live: live}, []time.Duration{0, 5 * time.Millisecond, 40 * time.Millisecond}
	t.Cleanup(func() { ta.app.bg.Wait(); hw, micFollowWait = old, wait })
	ta.st.Update(func(s *Settings) { s.Voice.Enabled, s.Voice.Mic = true, "afterparty_mic" })
	if ta.app.voice == nil {
		ta.app.voice = newVoice(ta.app)
	}
}

// Every press takes the vendor's state, whatever ours was and whatever else the press did; the sound stays on.
func TestMicButtonFollowsTheSpeaker(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	var vendor atomic.Bool
	read := func() (bool, error) { return vendor.Load(), nil }
	fakeVendorMic(t, ta, read, read)
	press := func(want bool) {
		t.Helper()
		vendor.Store(want)
		ta.onButton("micmute", "0")
		ta.app.bg.Wait()
		_, sound, _ := ta.vol.Get()
		c, on := ta.app.micLED()
		if ta.st.Voice().Muted != want || sound || on != want || (on && c != micOffColor) {
			t.Fatalf("vendor muted %v: ours %v, sound muted %v, light %v %v", want, ta.st.Voice().Muted, sound, on, c)
		}
	}
	press(true)
	press(false)
	press(true)
	ta.app.voice.SetMuted(false) // Home Assistant turned it on; the vendor's next press says "on"
	press(false)
	ta.app.voice.SetMuted(true)
	press(true)
	// off by Home Assistant right after a press that turned it on: stays off
	vendor.Store(false)
	ta.onButton("micmute", "0")
	if !waitFor(func() bool { return !ta.st.Voice().Muted }) {
		t.Fatal("not turned on")
	}
	ta.app.voice.SetMuted(true)
	ta.app.bg.Wait()
	if !ta.st.Voice().Muted {
		t.Fatal("Home Assistant's mute was undone")
	}
	// the same action on another button or from Home Assistant toggles ours
	ta.app.Do("smart")
	if ta.st.Voice().Muted {
		t.Fatal("smart did nothing")
	}
	// mapped to the microphone by the owner, also with the wait for a double press: counts once
	ta.st.Update(func(s *Settings) {
		s.Buttons = map[string]map[string]string{"mic": {"short": "voice_mute", "double": "voice_mute"}}
	})
	for _, want := range []bool{true, false} {
		vendor.Store(want)
		ta.onButton("micmute", "0")
		ta.app.bg.Wait()
		ta.app.runButton("mic", "short", ta.st.Snapshot()) // what the wait for a double press does at its end
		ta.app.runButton("mic", "double", ta.st.Snapshot())
		if ta.st.Voice().Muted != want {
			t.Fatalf("voice_mute on the mic button: off %v, want %v", !want, want)
		}
	}
	// pressed while the voice assistant is off: still off when it is turned on later
	ta.st.Update(func(s *Settings) { s.Voice.Enabled = false })
	vendor.Store(true)
	ta.onButton("micmute", "0")
	ta.app.bg.Wait()
	if !ta.st.Voice().Muted {
		t.Fatal("press ignored while the voice assistant was off")
	}
}

// The first reading can still be the state from before the press: "on" alone does not count.
func TestMicOnNeedsTwoReadings(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	var n atomic.Int32
	read := func() (bool, error) { return n.Add(1) > 1, nil }
	fakeVendorMic(t, ta, read, func() (bool, error) { return false, nil })
	ta.st.Update(func(s *Settings) { s.Voice.Muted = true })
	wentOn := false
	ta.app.Listen(func(kind string, _ map[string]any) { wentOn = wentOn || !ta.st.Voice().Muted })
	ta.app.followMic("micmute")
	ta.app.bg.Wait()
	if wentOn || !ta.st.Voice().Muted {
		t.Fatal("turned on by a single early reading")
	}
}

// A slow reading from an older press or from before a change must not turn the microphone on again.
func TestMicSlowReading(t *testing.T) {
	for _, newer := range []string{"press", "home assistant"} {
		ta := newTestApp(t, "2026-10-05 07:00:00")
		started, release := make(chan bool), make(chan bool)
		var n atomic.Int32
		fakeVendorMic(t, ta, func() (bool, error) {
			if n.Add(1) == 1 {
				started <- true
				<-release
				return false, nil // was "on" when it was read
			}
			return true, nil
		}, func() (bool, error) { return false, nil })
		ta.app.followMic("micmute")
		<-started
		if newer == "press" {
			ta.app.followMic("micmute")
			if !waitFor(func() bool { return ta.st.Voice().Muted }) {
				t.Fatal("not off")
			}
		} else {
			ta.app.voice.SetMuted(true)
		}
		close(release)
		ta.app.bg.Wait()
		if !ta.st.Voice().Muted {
			t.Fatal(newer, ": turned on by an old reading")
		}
	}
}

// Saving the voice settings with an old "on" leaves the microphone off.
func TestVoiceSettingsNeverTurnMicOn(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	w := &webServer{app: ta.app}
	save := func(body string) bool {
		t.Helper()
		if err := putVoiceSettings(w, httptest.NewRequest("PUT", "/", strings.NewReader(body))); err != nil {
			t.Fatal(err)
		}
		return ta.st.Voice().Muted
	}
	if save(`{"enabled":true,"mode":"local","muted":false}`) || !save(`{"enabled":true,"mode":"local","muted":true}`) ||
		!save(`{"enabled":true,"mode":"local","muted":false}`) || !save(`{"enabled":true,"mode":"local"}`) {
		t.Fatal("wrong state after saving")
	}
}

// Only both traces together turn the microphone on; an unreadable one turns it off.
func TestVendorMicMuted(t *testing.T) {
	is := func(m bool, err error) func() (bool, error) { return func() (bool, error) { return m, err } }
	bad := errors.New("x")
	for i, c := range []struct {
		saved, live func() (bool, error)
		off         bool
	}{{is(false, nil), is(false, nil), false}, {is(true, nil), is(false, nil), true}, {is(false, nil), is(true, nil), true},
		{is(false, bad), is(false, nil), true}, {is(false, nil), is(false, bad), true}} {
		ta := newTestApp(t, "2026-10-05 07:00:00")
		fakeVendorMic(t, ta, c.saved, c.live)
		ta.onButton("micmute", "0")
		ta.app.bg.Wait()
		if ta.st.Voice().Muted != c.off {
			t.Errorf("%d: off %v, want %v", i, !c.off, c.off)
		}
	}
}

func TestMicAtStartOnlyTurnsOff(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	file := filepath.Join(t.TempDir(), "mucmute")
	fakeVendorMic(t, ta, func() (bool, error) { return fileExists(file) }, nil)
	ta.app.micAtStart()
	if ta.st.Voice().Muted {
		t.Fatal("off without the file")
	}
	// muted while the connection to the vendor software was down: caught when it is back
	var back func()
	hw.vendorMic.again = func(f func()) { back = f }
	ta.app.watchVendorMic()
	os.WriteFile(file, nil, 0o600)
	back()
	os.Remove(file)
	ta.app.micAtStart()
	if !ta.st.Voice().Muted {
		t.Fatal("microphone on")
	}
}

// Recorded on a speaker: its file existed (muted) while the switch was off.
func TestParseSwitchMuted(t *testing.T) {
	head := "numid=102,iface=MIXER,name='mic'\n  ; type=BOOLEAN,access=rw------,values=2\n  : values="
	for in, want := range map[string]bool{"on,on\n": false, "off,off\n": true, "on,off\n": true} {
		if v, err := parseSwitchMuted(head + in); err != nil || v != want {
			t.Errorf("%q: %v %v", in, v, err)
		}
	}
	if _, err := parseSwitchMuted(""); err == nil {
		t.Error("empty output accepted")
	}
}

type lastRing struct{ f ringFrame }

func (r *lastRing) Write(f *ringFrame) error { r.f = *f; return nil }

// The red light goes out when the microphone is on again, although the ring is on hold for the vendor after a press.
func TestRedLightGoesOut(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	fakeVendorMic(t, ta, nil, nil)
	for _, mode := range []string{"off", "spectrum"} {
		ta.st.Update(func(s *Settings) { s.Viz.Mode, s.Voice.Muted = mode, true })
		r := &lastRing{}
		v := newVisualizer(ta.app, micRing{w: r, a: ta.app})
		v.scenes = []ringScene{ta.app.micScene}
		ta.app.viz = v
		v.step(time.Now())
		if r.f == (ringFrame{}) {
			t.Fatal(mode, ": no light while off")
		}
		ta.app.voice.SetMuted(false)
		v.HoldOn()
		v.step(time.Now())
		v.mu.Lock()
		v.holdOn = false
		v.mu.Unlock()
		for i := 0; i < 20; i++ {
			v.step(time.Now())
		}
		if r.f != (ringFrame{}) {
			t.Fatalf("%s: light still on: %v", mode, r.f)
		}
	}
}

func TestMigrateButtons(t *testing.T) {
	b := migrateButtons(map[string]map[string]string{"mic": {"short": "mute_toggle", "long": "stop_all"},
		"action": {"0": "radio_toggle"}, "action-long": {"0": "chime"}, "bluetooth": {"0": "none"}})
	if b["mic"]["short"] != "smart" || b["mic"]["long"] != "stop_all" || b["play"]["short"] != "radio_toggle" ||
		b["play"]["long"] != "chime" || b["bluetooth"]["short"] != "none" || len(b) != 3 {
		t.Fatalf("%v", b)
	}
	// learned under the speaker's name: it worked, so it stays
	if b := migrateButtons(map[string]map[string]string{"mic": {"short": "mute_toggle"}, "micmute": {"0": "briefing"}}); b["mic"]["short"] != "briefing" {
		t.Fatalf("%v", b)
	}
	// saved later under both: ours wins, and always the same one
	for i := 0; i < 20; i++ {
		m := map[string]map[string]string{"mic": {"short": "smart", "0": "chime"}, "action": {"0": "briefing", "1": "chime"}}
		if err := checkButtons(&m); err != nil || m["mic"]["short"] != "smart" || m["play"]["short"] != "briefing" {
			t.Fatalf("%v %v", m, err)
		}
	}
	if b := migrateButtons(nil); b == nil {
		t.Fatal("nil")
	}
}
