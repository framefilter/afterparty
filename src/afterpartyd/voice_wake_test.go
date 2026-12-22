package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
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

// localWakeSetup: Satellit im Modus local; das Mikrofon liefert 1 s Ruhe, "Hey Jarvis", dann Ruhe ohne Ende.
func localWakeSetup(t *testing.T) (*testApp, *voiceSat, net.Conn, chan bool) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.st.Update(func(s *Settings) {
		s.Voice = VoiceSettings{Enabled: true, Mic: "plughw:9,0", Mode: "local", WakeWord: "hey_jarvis", Allow: "127.0.0.1"}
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
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	v.ln, v.state = ln, "idle"
	go v.accept(ln)
	go v.Run()
	t.Cleanup(func() { stopVoice(t, v) })
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return ta, v, c, chimes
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

// untilAudio liest bis zum ersten Ton an Home Assistant und prüft dabei info, detection und run-pipeline.
func untilAudio(t *testing.T, c net.Conn, r *bufio.Reader) []string {
	var seen []string
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	for len(seen) == 0 || seen[len(seen)-1] != "audio-chunk" {
		ev, err := readWyoming(r)
		if err != nil {
			t.Fatalf("nach %v: %v", seen, err)
		}
		seen = append(seen, ev.Type)
		ok := true
		switch ev.Type {
		case "info":
			wake, _ := ev.Data["wake"].([]any)
			ok = len(wake) == 1 && strings.Contains(strings.ToLower(jsonText(wake)), "hey jarvis")
		case "detection":
			ok = wyStr(ev.Data, "name") == "hey_jarvis"
		case "run-pipeline":
			ok = ev.Data["start_stage"] == "asr" && ev.Data["restart_on_end"] == false
		}
		if !ok {
			t.Fatalf("%s: %v", ev.Type, ev.Data)
		}
	}
	return seen
}

// quietAfter: nach dem Leeren der Leitung kommt nichts mehr.
func quietAfter(c net.Conn, r *bufio.Reader) (string, bool) {
	time.Sleep(200 * time.Millisecond)
	c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	for {
		if _, err := readWyoming(r); err != nil {
			break
		}
	}
	c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if ev, err := readWyoming(r); err == nil {
		return ev.Type, false
	}
	return "", true
}

// Modus local: Das Aktivierungswort erkennt der Lautsprecher selbst. Vorher geht kein Ton an Home Assistant; nach
// dem Wort: Klang, detection, Pipeline ab der Spracherkennung, dann Ton bis zum erkannten Text.
func TestVoiceLocalWake(t *testing.T) {
	ta, v, c, chimes := localWakeSetup(t)
	r := bufio.NewReader(c)
	writeWyoming(c, "describe", nil, nil)
	writeWyoming(c, "run-satellite", nil, nil)
	if seen := untilAudio(t, c, r); strings.Join(seen, " ") != "info detection run-pipeline audio-chunk" {
		t.Fatalf("Reihenfolge: %v", seen)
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
	// erkannter Text: Ton hört auf, das Mikrofon hört weiter nur auf dem Gerät
	writeWyoming(c, "transcript", map[string]any{"text": "Wie spät ist es"}, nil)
	if typ, ok := quietAfter(c, r); !ok {
		t.Fatalf("nach dem Text noch %s", typ)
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

// countLink zählt den Ton, der an Home Assistant ginge.
type countLink struct {
	mu     sync.Mutex
	chunks int
}

func (l *countLink) sendAudio([]byte, int64) error {
	l.mu.Lock()
	l.chunks++
	l.mu.Unlock()
	return nil
}
func (l *countLink) startRun(string) error { return nil }
func (l *countLink) detected(string)       {}
func (l *countLink) endRun()               {}
func (l *countLink) close()                {}
func (l *countLink) String() string        { return "test" }
func (l *countLink) count() int            { l.mu.Lock(); defer l.mu.Unlock(); return l.chunks }

// Wechsel von "button" auf "local" während einer Aufnahme: Danach geht kein Ton mehr an Home Assistant, bis das
// Aktivierungswort fällt (die Aufnahme startet mit Erkenner neu).
func TestCaptureRestartsOnModeChange(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.st.Update(func(s *Settings) {
		s.Voice = VoiceSettings{Enabled: true, Mic: "plughw:9,0", Mode: "button", WakeWord: "hey_jarvis", Allow: "127.0.0.1"}
	})
	portsFile = t.TempDir() + "/ports.afterpartyd"
	wakeDir = testWakeDir(t)
	v := newVoice(ta.app)
	ta.voice = v
	v.arecord = func(string) *exec.Cmd {
		return exec.Command("sh", "-c", "while :; do head -c 2048 /dev/zero; sleep 0.02; done")
	}
	v.aplay = func(rate, width, ch int) *exec.Cmd { return exec.Command("sh", "-c", "cat >/dev/null") }
	l := &countLink{}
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
