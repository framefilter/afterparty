package main

import (
	"os/exec"
	"testing"
	"time"
)

func TestVoiceSceneStates(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	if ta.voiceScene(time.Now(), &ringFrame{}) {
		t.Fatal("ohne Sprachassistent")
	}
	ta.voice = newVoice(ta.app)
	ta.st.Update(func(s *Settings) { s.Voice.Enabled, s.Voice.Mic = true, "x" })
	for _, st := range []string{"listening", "thinking", "speaking"} {
		ta.voice.state = st
		var fr ringFrame
		if !ta.voiceScene(time.Now(), &fr) || fr == (ringFrame{}) {
			t.Fatalf("%s: kein Bild", st)
		}
	}
	ta.voice.state = "idle"
	if ta.voiceScene(time.Now(), &ringFrame{}) {
		t.Fatal("idle zeigt etwas")
	}
}

type memRing struct{ last ringFrame }

func (m *memRing) Write(f *ringFrame) error { m.last = *f; return nil }

// Solange das Mikrofon an Home Assistant streamt, leuchtet eine LED, über jedem anderen Bild und allein.
func TestMicIndicator(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.voice = newVoice(ta.app)
	mem := &memRing{}
	ta.viz = newVisualizer(ta.app, micRing{w: mem, a: ta.app})
	ta.st.Update(func(s *Settings) { s.Viz.Mode = "off" })
	var fr ringFrame
	if ta.micScene(time.Now(), &fr) {
		t.Fatal("Mikrofon aus, trotzdem Bild")
	}
	ta.viz.ring.Write(&ringFrame{})
	if mem.last != (ringFrame{}) {
		t.Fatal("Mikrofon aus, trotzdem LED")
	}
	ta.voice.micOn = true
	if !ta.micScene(time.Now(), &fr) {
		t.Fatal("Mikrofon streamt, Ring bleibt dunkel")
	}
	ta.viz.ring.Write(&fr)
	if mem.last == (ringFrame{}) {
		t.Fatal("Mikrofon streamt, keine LED")
	}
	ta.st.Update(func(s *Settings) { s.Viz.Mode = "static" })
	if ta.micScene(time.Now(), &fr) {
		t.Fatal("statischer Ring verdrängt")
	}
}

// Auf dem Gerät hing die Aufnahme 8 Tage: afterpartyd hörte auf zu lesen, schickte arecord SIGTERM und wartete auf
// sein Ende. arecord steckte aber im Schreiben in die volle Pipe (Signal mit SA_RESTART: das Schreiben läuft weiter)
// und endete nie; das Mikrofon blieb belegt und die Aufnahme galt als laufend, auch stummgeschaltet.
func TestStopRecorderUnblocksFullPipe(t *testing.T) {
	cmd := exec.Command("sh", "-c", "trap '' TERM; exec cat /dev/zero") // ignoriert TERM, schreibt ohne Ende
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	setPgid(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // Pipe läuft voll
	done := make(chan struct{})
	go func() {
		stopRecorder(cmd, out)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		cmd.Process.Kill()
		t.Fatal("stopRecorder hängt, solange der Recorder in die volle Pipe schreibt")
	}
}
