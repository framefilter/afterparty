package main

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"afterparty/wakeword"
)

// testWakeDir: Modellverzeichnis wie auf dem Gerät mit dem Prüfmodell aus afterparty/wakeword (die ausgelieferten
// Modelle holt erst der Bau, tools/build-wake-models.sh).
func testWakeDir(t *testing.T) string {
	dir := t.TempDir()
	b, err := os.ReadFile("../wakeword/testdata/hey_jarvis.tflite")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "hey_jarvis.tflite"), b, 0o644)
	os.WriteFile(filepath.Join(dir, "hey_jarvis.json"), []byte(`{"type":"micro","wake_word":"Hey Jarvis",
"author":"Kevin Ahrendt","model":"hey_jarvis.tflite","trained_languages":["en"],"version":2,
"micro":{"probability_cutoff":0.97,"sliding_window_size":5}}`), 0o644)
	return dir
}

// localWakeSetup: Satellit im Modus local mit einer Attrappe von Home Assistant (noch nicht verbunden, connectHA); das
// Mikrofon liefert 1 s Ruhe, "Hey Jarvis", dann Ruhe ohne Ende.
func localWakeSetup(t *testing.T) (*testApp, *voiceSat, *fakeHA, chan bool) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.st.Update(func(s *Settings) {
		s.Voice = VoiceSettings{Enabled: true, Mic: "plughw:9,0", Mode: "local", WakeWord: "hey_jarvis"}
	})
	portsFile = t.TempDir() + "/ports.afterpartyd"
	wakeDir = testWakeDir(t)
	wav, err := os.ReadFile("../wakeword/testdata/hey_jarvis_1.wav")
	if err != nil {
		t.Fatal(err)
	}
	pcm := filepath.Join(t.TempDir(), "mic.raw")
	quiet := make([]byte, 2*16000)
	os.WriteFile(pcm, append(append(append([]byte(nil), quiet...), wav[44:]...), quiet...), 0o644)
	v := newVoice(ta.app)
	ta.voice = v
	v.arecord = func(string) *exec.Cmd {
		// MIC_HOLD: solange diese Datei existiert, liefert das Mikrofon nichts (Tests, die vorher etwas umschalten)
		return exec.Command("sh", "-c", `while [ -n "$MIC_HOLD" ] && [ -e "$MIC_HOLD" ]; do sleep 0.02; done; `+
			"cat "+pcm+"; while :; do head -c 2048 /dev/zero; sleep 0.02; done")
	}
	chimes := make(chan bool, 4)
	v.aplay = func(rate, width, ch int) *exec.Cmd {
		chimes <- rate == 48000 && ch == 2
		return exec.Command("sh", "-c", "cat >/dev/null")
	}
	l := &fakeHA{}
	v.state = "idle"
	go v.Run()
	t.Cleanup(func() { stopVoice(t, v) })
	return ta, v, l, chimes
}

// connectHA: Home Assistant verbindet sich (wie nach dem Abonnieren über die ESPHome-API).
func connectHA(v *voiceSat, l *fakeHA) {
	v.mu.Lock()
	v.active = l
	v.mu.Unlock()
	v.setState("idle")
	v.wake()
}

// stopVoice beendet den Satelliten eines Tests und wartet, bis seine Mikrofon-Schleife zu Ende ist. v.Run läuft
// weiter (wie im Dienst, ohne Ende), greift danach aber nicht mehr auf wakeDir und die anderen Paketvariablen zu, die
// der nächste Test neu setzt (sonst meldet der Race-Detector das, je nach Last).
func stopVoice(t *testing.T, v *voiceSat) {
	v.shutdown()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		v.mu.Lock()
		on := v.micOn
		v.mu.Unlock()
		if !on {
			return
		}
		if time.Now().After(end) {
			t.Errorf("voice: microphone loop still running 5 s after shutdown")
			return
		}
	}
}

// Modus local: Das Aktivierungswort erkennt der Lautsprecher selbst. Vorher geht kein Ton an Home Assistant; nach
// dem Wort: Klang, detection, Pipeline ab der Spracherkennung, dann Ton bis zum erkannten Text.
func TestVoiceLocalWake(t *testing.T) {
	ta, v, l, chimes := localWakeSetup(t)
	connectHA(v, l)
	if !waitFor(func() bool { return slices.Contains(l.sent(), "audio") }) {
		t.Fatalf("kein Ton an Home Assistant: %v", l.sent())
	}
	if seen := strings.Join(l.sent(), ", "); seen != "detection hey_jarvis, run Hey Jarvis, audio" {
		t.Fatalf("Reihenfolge: %s", seen)
	}
	select {
	case ok := <-chimes:
		if !ok {
			t.Fatal("Klang im falschen Format")
		}
	case <-time.After(time.Second):
		t.Fatal("kein Klang nach dem Aktivierungswort")
	}
	if !v.Status().Streaming {
		t.Fatal("Mikrofon-LED aus, obwohl Ton an Home Assistant geht")
	}
	// erkannter Text (Home Assistant: Ende der Spracherkennung): Ton hört auf, das Mikrofon hört weiter nur auf dem Gerät
	v.mu.Lock()
	v.ptt = time.Time{}
	v.mu.Unlock()
	v.wake()
	time.Sleep(200 * time.Millisecond)
	n := l.count()
	time.Sleep(300 * time.Millisecond)
	if l.count() != n {
		t.Fatalf("nach dem Text noch Ton: %d -> %d Blöcke", n, l.count())
	}
	if st := v.Status(); st.Streaming || !st.Local {
		t.Fatalf("nach dem Text: %+v", st)
	}
	// stumm: kein Mikrofon, keine Erkennung
	ta.st.Update(func(s *Settings) { s.Voice.Muted = true })
	v.wake()
	time.Sleep(150 * time.Millisecond)
	if _, _, ok := v.level(); ok {
		t.Fatal("Mikrofon läuft trotz Stummschaltung")
	}
}

// Ein Treffer kommt mit Wahrscheinlichkeit und Einstellung ins Protokoll, damit sich falsche Auslöser beurteilen
// lassen.
func TestWakeHitInfo(t *testing.T) {
	b, err := os.ReadFile("../wakeword/testdata/hey_jarvis.tflite")
	if err != nil {
		t.Fatal(err)
	}
	d, err := wakeword.NewDetector("hey_jarvis", b, 0.97, 5)
	if err != nil {
		t.Fatal(err)
	}
	wav, err := os.ReadFile("../wakeword/testdata/hey_jarvis_1.wav")
	if err != nil {
		t.Fatal(err)
	}
	s := make([]int16, 16000+len(wav[44:])/2+8000)
	for i := range len(wav[44:]) / 2 {
		s[16000+i] = int16(binary.LittleEndian.Uint16(wav[44+2*i:]))
	}
	if hit, _ := d.Feed(s); !hit {
		t.Fatal("kein Treffer")
	}
	got := wakeHitInfo(d)
	if !regexp.MustCompile(`^hey_jarvis, p=(0\.9[7-9]|1\.00), cutoff 0\.97, window 5$`).MatchString(got) {
		t.Fatalf("Protokoll: %q", got)
	}
}

// Die Liste der Aktivierungswörter kommt aus den Modellen auf dem Gerät.
func TestWakeModels(t *testing.T) {
	wakeDir = testWakeDir(t)
	got := wakeModels(nil, "")
	if len(got) < 1 || got[0].Name != "hey_jarvis" || got[0].Phrase != "Hey Jarvis" || got[0].Cutoff != 0.97 || got[0].Window != 5 {
		t.Fatalf("%+v", got)
	}
	for _, bad := range []string{"../x", "Hey Jarvis", "a/b", ""} {
		s := VoiceSettings{Mode: "local", WakeWord: bad}
		if err := s.check(); err == nil && bad != "" {
			t.Errorf("Aktivierungswort %q angenommen", bad)
		}
	}
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// fakeHA: Home Assistant als Attrappe der Verbindung; zählt den Ton und hält fest, was hinausginge
// ("detection <Wort>", "run <Wortform>", "audio" für den ersten Block danach).
type fakeHA struct {
	mu     sync.Mutex
	chunks int
	events []string
}

func (l *fakeHA) add(e string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e == "audio" {
		l.chunks++
		if n := len(l.events); n > 0 && l.events[n-1] == "audio" {
			return
		}
	}
	l.events = append(l.events, e)
}
func (l *fakeHA) sendAudio([]byte, int64) error { l.add("audio"); return nil }
func (l *fakeHA) startRun(p string) error       { l.add("run " + p); return nil }
func (l *fakeHA) detected(name string)          { l.add("detection " + name) }
func (l *fakeHA) endRun()                       {}
func (l *fakeHA) close()                        {}
func (l *fakeHA) String() string                { return "test" }
func (l *fakeHA) count() int                    { l.mu.Lock(); defer l.mu.Unlock(); return l.chunks }
func (l *fakeHA) sent() []string                { l.mu.Lock(); defer l.mu.Unlock(); return slices.Clone(l.events) }

// A recorder that runs but delivers nothing (sound hardware stalled) is replaced, and then the wake word works again.
func TestCaptureHangs(t *testing.T) {
	fastMic(t)
	_, v, l, _ := localWakeSetup(t)
	works, starts := v.arecord, atomic.Int32{}
	v.arecord = func(dev string) *exec.Cmd {
		if starts.Add(1) <= 2 {
			return exec.Command("sh", "-c", "head -c 2048 /dev/zero; sleep 60")
		}
		return works(dev)
	}
	connectHA(v, l)
	if !waitFor(func() bool { return slices.Contains(l.sent(), "audio") }) {
		t.Fatalf("still deaf after %d starts: %v", starts.Load(), l.sent())
	}
	if !waitFor(func() bool { return v.Status().ErrorEn == "" }) {
		t.Fatalf("error stays: %s", v.Status().ErrorEn)
	}
}

// While a recorder that cannot be ended is still there, no other one starts.
func TestCaptureStuckRecorder(t *testing.T) {
	stuck := make(chan struct{})
	v := &voiceSat{micStuck: stuck}
	if !v.micPause() {
		t.Fatal("starts another one")
	}
	close(stuck)
	if v.micPause() || v.micStuck != nil {
		t.Fatal("does not go on after its end")
	}
}

// fastMic: the limits for a hanging microphone in fractions of a second; before the setup, so that they outlive it.
func fastMic(t *testing.T) {
	s, r, m := micSilence, micRetry, micSteady
	micSilence, micRetry, micSteady = 300*time.Millisecond, 50*time.Millisecond, 500*time.Millisecond
	t.Cleanup(func() { micSilence, micRetry, micSteady = s, r, m })
}

// A microphone that hangs again after a block at every start: tries get rarer, a request still ends at its deadline, and
// off means off at once, also in the pause.
func TestCaptureHangsForGood(t *testing.T) {
	fastMic(t)
	ta, v, l, _ := localWakeSetup(t)
	starts := atomic.Int32{}
	v.arecord = func(string) *exec.Cmd {
		starts.Add(1)
		return exec.Command("sh", "-c", "head -c 2048 /dev/zero; sleep 60")
	}
	connectHA(v, l)
	if !waitFor(func() bool { return starts.Load() >= 2 }) {
		t.Fatal("not started again")
	}
	if err := v.PushToTalk(); err != nil {
		t.Fatal(err)
	}
	v.mu.Lock()
	v.ptt, v.until = time.Now(), time.Now().Add(200*time.Millisecond)
	v.mu.Unlock()
	if !waitFor(func() bool { return v.Status().State == "idle" }) {
		t.Fatalf("request does not end: %s", v.Status().State)
	}
	time.Sleep(3 * time.Second)
	if n := starts.Load(); n > 9 {
		t.Fatalf("%d starts, tries do not get rarer", n)
	}
	ta.st.Update(func(s *Settings) { s.Voice.Muted = true })
	v.wake()
	time.Sleep(500 * time.Millisecond) // one running try may still wait for its block
	n := starts.Load()
	v.mu.Lock()
	on := v.micOn
	v.mu.Unlock()
	if on {
		t.Fatal("recorder still there after switching the microphone off")
	}
	time.Sleep(1200 * time.Millisecond)
	if starts.Load() != n {
		t.Fatal("started again although off")
	}
}

// Wechsel von "button" auf "local" während einer Aufnahme: Danach geht kein Ton mehr an Home Assistant, bis das
// Aktivierungswort fällt (die Aufnahme startet mit Erkenner neu).
func TestCaptureRestartsOnModeChange(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.st.Update(func(s *Settings) {
		s.Voice = VoiceSettings{Enabled: true, Mic: "plughw:9,0", Mode: "button", WakeWord: "hey_jarvis"}
	})
	portsFile = t.TempDir() + "/ports.afterpartyd"
	wakeDir = testWakeDir(t)
	v := newVoice(ta.app)
	ta.voice = v
	v.arecord = func(string) *exec.Cmd {
		return exec.Command("sh", "-c", "while :; do head -c 2048 /dev/zero; sleep 0.02; done")
	}
	l := &fakeHA{}
	v.mu.Lock()
	v.active, v.state, v.ptt = l, "idle", time.Now().Add(500*time.Millisecond)
	v.mu.Unlock()
	go v.Run()
	t.Cleanup(func() { stopVoice(t, v) })
	time.Sleep(200 * time.Millisecond)
	ta.st.Update(func(s *Settings) { s.Voice.Mode = "local" })
	time.Sleep(800 * time.Millisecond) // Taste ist abgelaufen
	n := l.count()
	time.Sleep(500 * time.Millisecond)
	if n == 0 || l.count() != n {
		t.Fatalf("Ton an Home Assistant nach dem Wechsel: %d -> %d Blöcke", n, l.count())
	}
}
