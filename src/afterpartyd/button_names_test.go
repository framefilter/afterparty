package main

import (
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

// With the defaults the mic button turns the microphone off and on, not the sound, and one LED shows it in red.
func TestMicButtonTurnsMicrophoneOff(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.st.Update(func(s *Settings) { s.Voice.Enabled, s.Voice.Mic = true, "afterparty_mic" })
	if ta.app.voice == nil {
		ta.app.voice = newVoice(ta.app)
	}
	for _, off := range []bool{true, false} {
		buttonQueue(ta.app)([]any{"micmute", 0})
		if !waitFor(func() bool { return ta.st.Snapshot().Voice.Muted == off }) {
			t.Fatalf("microphone off: want %v", off)
		}
		if _, sound, _ := ta.vol.Get(); sound {
			t.Fatal("the sound was muted")
		}
		var fr ringFrame
		if c, on := ta.app.micLED(); on != off || (off && c != micOffColor) || ta.app.micScene(time.Now(), &fr) != off {
			t.Fatalf("LED %v %v, microphone off %v", c, on, off)
		}
	}
	ta.st.Update(func(s *Settings) { s.Voice.Enabled = false })
	ta.onButton("micmute", "0")
	if _, sound, _ := ta.vol.Get(); !sound {
		t.Fatal("without the voice assistant the button mutes the sound")
	}
}

func TestMigrateButtons(t *testing.T) {
	b := map[string]map[string]string{"mic": {"short": "mute_toggle", "long": "stop_all"}, "action": {"short": "radio_toggle"}}
	migrateButtons(b)
	if b["mic"]["short"] != "smart" || b["mic"]["long"] != "stop_all" || b["play"]["short"] != "radio_toggle" || b["action"] != nil {
		t.Fatalf("%v", b)
	}
	migrateButtons(nil)
}
