package main

import (
	"testing"
	"time"
)

// Der Ring fragt 25-mal je Sekunde jede Szene ab. Sie dürfen dafür nicht alle Einstellungen kopieren (Snapshot:
// JSON hin und zurück); auf dem Gerät kostete das allein rund ein Zehntel eines Kerns.
func TestScenesReadSettingsCheaply(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.st.Update(func(s *Settings) {
		s.Voice = VoiceSettings{Enabled: true, Mic: "plughw:9,0", Mode: "local", Allow: "192.0.2.7"}
		s.Viz.TimerRing = true
		s.Timers = []Timer{{ID: "a", Name: "Tee", End: time.Now().Add(time.Minute), Total: 120}}
		for range 40 {
			s.Radio = append(s.Radio, Preset{Name: "Sender", URL: "https://radio.example/stream"})
		}
	})
	ta.voice = newVoice(ta.app)
	var fr ringFrame
	for name, f := range map[string]func(){
		"voiceScene": func() { ta.voiceScene(time.Now(), &fr) },
		"timerScene": func() { ta.timerScene(time.Now(), &fr) },
	} {
		if n := testing.AllocsPerRun(50, f); n > 5 {
			t.Errorf("%s: %.0f Allokationen je Bild", name, n)
		}
	}
}
