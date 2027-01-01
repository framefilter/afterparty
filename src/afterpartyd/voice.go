package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"afterparty/wakeword"
)

// Sprachassistent: Der Lautsprecher ist ein Sprachgerät für Home Assistant (Assist) über die ESPHome-API
// (esphome_voice.go). Das Aktivierungswort erkennt der Lautsprecher selbst (Modus "local", voice_wake.go); erst danach
// geht Ton an Home Assistant, bis zum erkannten Text. Modus "button": zugehört wird nur nach der Aktion "voice" (Taste,
// Oberfläche). Die Antwort spielt über "afterparty_announce"; die Musik wird solange abgesenkt, das Mikrofon schickt
// währenddessen Stille (keine Echounterdrückung: sonst hörte sich der Lautsprecher selbst). Der Leuchtring zeigt
// Zuhören (blau, pulsierend), Nachdenken (kreisend) und Sprechen.
//
// Welches ALSA-Gerät die Mikrofone liefert, ist am Gerät zu prüfen (scripts/smoke.sh listet und misst die
// Aufnahmegeräte); ohne Eintrag (Voice.Mic) bleibt der Satellit aus.
//
// Zugehört wird erst, wenn Home Assistant mit dem Schlüssel des Lautsprechers verbunden ist (esphomeapi/pairing.go), und
// solange das Mikrofon Ton schickt, leuchtet eine LED auf dem Ring (micRing).

type VoiceSettings struct {
	Enabled bool   `json:"enabled"`
	Mic     string `json:"mic"`    // ALSA-Aufnahmegerät, z. B. "afterparty_mic" (Tonkette des Zielgeräts) oder "plughw:2,0"
	Mode    string `json:"mode"`   // local (Aktivierungswort auf dem Gerät, voice_wake.go) | button
	Area    string `json:"area"`   // Bereich in Home Assistant (optional)
	DuckDB  int    `json:"duckDB"` // Musik während Zuhören und Antwort absenken
	Muted   bool   `json:"muted"`  // Mikrofon aus (Privatsphäre)
	// Aktivierungswörter im Modus local: WakeWords sind die Plätze (höchstens 2, wie wake_word und wake_word_2 in
	// Home Assistant, jeder mit eigenem Assistenten); WakeOff: keines, dann hört der Lautsprecher nur nach einem
	// Tastendruck zu. WakeWord ist das Feld älterer Versionen und nennt immer ein eingebautes Wort (das erste der
	// Plätze, sonst das bisherige): fällt der Lautsprecher auf eine ältere Version zurück, hört er darauf statt auf ein
	// Modell, das sie nicht kennt. HiddenWakeWords: ausgeblendete eingebaute (nirgends angeboten, nie Ersatz).
	WakeWord        string   `json:"wakeWord,omitempty"`
	WakeWords       []string `json:"wakeWords,omitempty"`
	WakeOff         bool     `json:"wakeOff,omitempty"`
	HiddenWakeWords []string `json:"hiddenWakeWords,omitempty"`
	WakeSilent      bool     `json:"wakeSilent,omitempty"` // no tone after the wake word (switch "Wake sound")
	WakeSens        string   `json:"wakeSens,omitempty"`   // wakeSensitivities: "" (each model's own limit) | moderate | very
}

func defaultVoice() VoiceSettings {
	return VoiceSettings{Enabled: true, Mic: "afterparty_mic", Mode: "local", DuckDB: 40}
}

const (
	micRate  = 16000
	micChunk = 2048 // Bytes = 1024 Abtastwerte = 64 ms
)

type voiceStatus struct {
	Enabled    bool   `json:"enabled"`
	Connected  bool   `json:"connected"` // Home Assistant verbunden (run-satellite)
	State      string `json:"state"`     // off | idle | listening | thinking | speaking
	Streaming  bool   `json:"streaming"` // Mikrofon schickt Ton an Home Assistant
	Local      bool   `json:"local"`     // Mikrofon hört nur auf dem Gerät auf das Aktivierungswort
	LastHeard  string `json:"lastHeard"`
	LastAnswer string `json:"lastAnswer"`
	Error      string `json:"error"`
	ErrorEn    string `json:"errorEn"`
	Muted      bool   `json:"muted"`

	WakeTest *wakeTestStatus `json:"wakeTest,omitempty"` // Probe eines Aktivierungsworts (wake_live.go)
}

type voiceSat struct {
	a  *app
	mu sync.Mutex

	active   voiceLink
	local    bool // Modus local: Mikrofon läuft, Ton bleibt auf dem Gerät (keine LED)
	dets     []*wakeword.Detector
	hear     hearing                  // what was heard, for the log (voice_hear.go)
	detSens  string                   // WakeSens that dets were loaded with
	test     atomic.Pointer[wakeTest] // Probe eines Aktivierungsworts (eigene Sperre: micWanted hält v.mu)
	ptt      time.Time                // Taste: bis dahin schicken
	pttRun   bool                     // die laufende Pipeline kam von der Taste
	speaking bool
	state    string
	until    time.Time // Ende der Unterhaltung spätestens
	heard    string
	answer   string
	errText  string
	errEn    string
	ducked   bool
	micOn    bool
	lvlRMS   float64 // Pegel des letzten Blocks (dBFS), für die Anzeige in der Oberfläche
	lvlPeak  float64
	lvlAt    time.Time
	kick     chan struct{}
	applyMu  sync.Mutex

	// failed recordings in a row, when the last one failed, when the running one began (only the loop of Run)
	micFails          int
	micFailed, micGot time.Time
	micStuck          <-chan struct{} // a recorder that could not be ended; no other one before it is gone

	pausedTimers map[string]string // Timer per Sprache, gerade angehalten: Kennung -> Name (voice_ha.go)

	// austauschbar für Tests
	arecord func(dev string) *exec.Cmd
	aplay   func(rate, width, ch int) *exec.Cmd // Klang nach dem Aktivierungswort
}

func newVoice(a *app) *voiceSat {
	v := &voiceSat{a: a, state: "off", kick: make(chan struct{}, 1), pausedTimers: map[string]string{}}
	v.arecord = func(dev string) *exec.Cmd {
		return exec.Command("arecord", "-q", "-D", dev, "-f", "S16_LE", "-r", fmt.Sprint(micRate), "-c", "1", "-t", "raw")
	}
	v.aplay = func(rate, width, ch int) *exec.Cmd {
		f := map[int]string{1: "S8", 2: "S16_LE", 4: "S32_LE"}[width]
		if f == "" {
			f = "S16_LE"
		}
		return exec.Command("aplay", "-q", "-D", "afterparty_announce", "-f", f, "-r", fmt.Sprint(rate), "-c", fmt.Sprint(ch), "-t", "raw")
	}
	return v
}

func (v *voiceSat) settings() VoiceSettings { return v.a.st.Voice() }

// Apply wendet die Einstellungen an (beim Start und nach jeder Änderung): die ESPHome-API, über die
// Home Assistant den Sprachassistenten nutzt, liest sie dabei neu.
func (v *voiceSat) Apply() {
	v.applyMu.Lock() // Aufrufe aus Einstellungen (Sprachassistent, Home Assistant) nacheinander
	defer v.applyMu.Unlock()
	set := v.settings()
	if v.ready(set) {
		v.mu.Lock()
		v.errText, v.errEn = "", ""
		v.mu.Unlock()
	}
	v.wake()
	if v.a.esphome != nil {
		v.a.esphome.Apply()
	}
	v.a.writePorts()
}

// shutdown trennt Home Assistant vom Satelliten (Tests; die Verbindung selbst gehört der ESPHome-API).
func (v *voiceSat) shutdown() {
	v.mu.Lock()
	act := v.active
	v.active, v.state = nil, "off"
	v.mu.Unlock()
	if act != nil {
		act.close()
	}
	v.endInteraction()
	v.wake()
}

func (v *voiceSat) setErr(err error) {
	v.mu.Lock()
	v.errText, v.errEn = err.Error(), english(err)
	v.mu.Unlock()
	logf("Voice assistant: %v", err)
	v.a.emit("voice", nil)
}

func (v *voiceSat) wake() {
	select {
	case v.kick <- struct{}{}:
	default:
	}
}

func (v *voiceSat) Status() voiceStatus {
	set := v.settings()
	v.mu.Lock()
	defer v.mu.Unlock()
	st := v.state
	if !v.ready(set) {
		st = "off"
	}
	return voiceStatus{Enabled: set.Enabled, Connected: v.active != nil, State: st, Streaming: v.micOn && !v.local, Local: v.local,
		LastHeard: v.heard, LastAnswer: v.answer, Error: v.errText, ErrorEn: v.errEn, Muted: set.Muted, WakeTest: v.wakeTestStatus()}
}

func (v *voiceSat) setState(s string) {
	v.mu.Lock()
	ch := v.state != s
	v.state = s
	v.mu.Unlock()
	if ch {
		v.a.emit("voice", map[string]any{"state": s})
	}
}

// beginInteraction: Musik absenken, Frist setzen (endet spätestens nach 40 s von selbst).
func (v *voiceSat) beginInteraction() {
	set := v.settings()
	v.mu.Lock()
	v.until = time.Now().Add(40 * time.Second)
	duck := !v.ducked && set.DuckDB > 0
	v.ducked = v.ducked || duck
	v.mu.Unlock()
	if duck && v.a.mix != nil {
		v.a.mix.DuckVoice(set.DuckDB)
	}
}

// endInteraction: Musik zurück, Ring aus.
func (v *voiceSat) endInteraction() {
	v.mu.Lock()
	ducked, w := v.ducked, v.active
	v.ducked, v.pttRun, v.ptt, v.until, v.speaking = false, false, time.Time{}, time.Time{}, false
	v.mu.Unlock()
	if ducked && v.a.mix != nil {
		v.a.mix.DuckVoice(0)
	}
	if w != nil {
		w.endRun()
	}
	if v.Status().State != "off" {
		v.setState("idle")
	}
	v.wake()
}

func setPgid(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// stopRecorder beendet arecord oder aplay samt Prozessgruppe. Erst die Pipe schließen: Ein Recorder, der in die volle
// Pipe schreibt, bekäme sonst nie mit, dass niemand mehr liest (SIGTERM unterbricht das Schreiben nicht, es läuft
// danach weiter), und Wait wartete ewig. Endet er nicht binnen 2 s, SIGKILL. stuck: not even then, closed at its end.
func stopRecorder(cmd *exec.Cmd, pipe io.Closer) (stuck <-chan struct{}) {
	if pipe != nil {
		pipe.Close()
	}
	syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		select {
		case <-done:
		case <-time.After(5 * time.Second): // stuck in the kernel: it must not take the voice assistant with it
			logf("Voice assistant: %s cannot be ended (timeout)", cmd.Path)
			return done
		}
	}
	return nil
}

// PushToTalk: zuhören ab der Spracherkennung (Taste, Oberfläche).
func (v *voiceSat) PushToTalk() error {
	set := v.settings()
	if !v.ready(set) {
		return uiErrorf("voice assistant is off", "Sprachassistent ist aus")
	}
	if set.Muted {
		return uiErrorf("microphone is off", "Mikrofon ist aus")
	}
	v.mu.Lock()
	w := v.active
	v.mu.Unlock()
	if w == nil {
		return uiErrorf("Home Assistant is not connected", "Home Assistant ist nicht verbunden")
	}
	return v.listen(w, "")
}

// listen: Pipeline ab der Spracherkennung, Ton bis zum erkannten Text (höchstens 20 s); Taste oder Aktivierungswort.
func (v *voiceSat) listen(w voiceLink, phrase string) error {
	v.mu.Lock()
	v.ptt, v.pttRun = time.Now().Add(20*time.Second), true
	prev := v.state
	v.mu.Unlock()
	// Zustand vor der Anfrage: Home Assistant kann antworten (erkannter Text -> "thinking"), bevor startRun zurückkommt
	v.setState("listening")
	if err := w.startRun(phrase); err != nil {
		v.setState(prev)
		return err
	}
	v.beginInteraction()
	v.wake()
	return nil
}

// ToggleMute schaltet das Mikrofon aus/an (Aktion voice_mute).
func (v *voiceSat) ToggleMute() error {
	return v.SetMuted(!v.settings().Muted)
}

// micWanted: soll das Mikrofon gerade laufen?
func (v *voiceSat) micWanted() (voiceLink, bool) {
	set := v.settings()
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.active == nil || !v.ready(set) || set.Muted {
		return v.active, false
	}
	return v.active, time.Now().Before(v.ptt) || len(v.listenWords(set)) > 0
}

// sendNow: Ton geht gerade an Home Assistant (nach Taste oder Aktivierungswort).
func (v *voiceSat) sendNow() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return time.Now().Before(v.ptt)
}

// Run: Mikrofon nach Bedarf starten/stoppen, Ton an Home Assistant; Unterhaltungen mit Frist beenden.
func (v *voiceSat) Run() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		if w, want := v.micWanted(); want && !v.micPause() {
			v.capture(w)
			continue
		}
		v.mu.Lock()
		over := !v.until.IsZero() && time.Now().After(v.until)
		v.mu.Unlock()
		if over {
			v.endInteraction()
		}
		select {
		case <-v.kick:
		case <-t.C:
		}
	}
}

// capture läuft, solange das Mikrofon gebraucht wird.
func (v *voiceSat) capture(w voiceLink) {
	set := v.settings()
	cmd := v.arecord(set.Mic)
	childProc(cmd) // ends with us, also when it hangs: it would hold the sound hardware
	out, err := cmd.StdoutPipe()
	cmd.Stderr = &alsaTraceFilter{w: os.Stderr}
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		v.setErr(uiErrorf("microphone %s: %v", "Mikrofon %s: %v", set.Mic, err))
		time.Sleep(5 * time.Second)
		return
	}
	v.micStarted(set)
	defer func() {
		v.micStuck = stopRecorder(cmd, out)
		v.mu.Lock()
		v.micOn, v.local = false, false
		v.mu.Unlock()
		v.a.emit("voice", nil)
	}()
	// Inzwischen abgeschaltet (zwischen micWanted und micOn): nichts mehr laden. Wer micOn aus gesehen hat, darf
	// sich darauf verlassen, dass hier nichts mehr geschieht (stopVoice in den Tests).
	if _, want := v.micWanted(); !want {
		return
	}
	words := v.listenWords(set)
	var grp *wakeword.Group
	if len(words) > 0 {
		dets := v.detectors(words)
		if len(dets) == 0 {
			time.Sleep(5 * time.Second)
			return
		}
		grp = wakeword.NewGroup(dets...)
		grp.Reset() // not what the models heard while loading
	}
	v.hear.start()
	buf := make([]byte, micChunk)
	zero := make([]byte, micChunk)
	samples := make([]int16, micChunk/2)
	start := time.Now()
	for {
		if !v.readMic(out, buf, set.Mic) {
			return
		}
		rms, peak := levelS16(buf)
		v.hear.block(time.Now(), rms, peak)
		v.mu.Lock()
		v.lvlRMS, v.lvlPeak, v.lvlAt = rms, peak, time.Now()
		v.mu.Unlock()
		if !v.stillWanted(w, words) {
			v.micWorks(set.Mic, micSteady/12) // the button records for some seconds only
			return
		}
		v.mu.Lock()
		speaking, over := v.speaking, !v.until.IsZero() && time.Now().After(v.until)
		v.mu.Unlock()
		if over {
			v.endInteraction()
		}
		if v.keepLocal(grp) {
			if !speaking { // die eigene Antwort könnte das Wort enthalten
				v.hearWake(w, grp, buf, samples)
			}
			continue
		}
		data := buf
		if speaking {
			data = zero // eigene Antwort nicht aufnehmen
		}
		ts := time.Since(start).Milliseconds()
		if err := w.sendAudio(data, ts); err != nil {
			w.close()
			return
		}
	}
}

// micStarted: the recorder runs. Before its first block the light already says whether sound leaves the speaker.
func (v *voiceSat) micStarted(set VoiceSettings) {
	v.mu.Lock()
	v.micOn, v.local = true, set.Mode == "local" && !time.Now().Before(v.ptt)
	v.mu.Unlock()
	v.micGot = time.Now()
	v.a.emit("voice", nil)
}

// micSilence: a running recorder delivers a block every 64 ms, also in a quiet room. Nothing at all for this long means it
// hangs (sound hardware stalled); without a limit the speaker would be deaf from then on and nobody would know.
var micSilence = 10 * time.Second

// micRetry: pause before the recorder starts again, doubled with every failure up to a minute. micSteady: sound for this
// long ends the count; a stalled device may still deliver a block or two at every start.
var micRetry, micSteady = 3 * time.Second, time.Minute

// readMic fills buf with the next block. false: the recording ended or hangs.
func (v *voiceSat) readMic(out io.ReadCloser, buf []byte, mic string) bool {
	if d, ok := out.(interface{ SetReadDeadline(time.Time) error }); ok {
		d.SetReadDeadline(time.Now().Add(micSilence))
	}
	_, err := io.ReadFull(out, buf)
	if err == nil {
		v.micWorks(mic, micSteady)
		return true
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		v.setErr(uiErrorf("microphone %s hangs (timeout), starting it again", "Mikrofon %s hängt (Zeitüberschreitung), es wird neu gestartet", mic))
	} else {
		v.setErr(uiErrorf("microphone %s stopped delivering audio", "Mikrofon %s liefert nichts mehr", mic))
	}
	v.micFails, v.micFailed = v.micFails+1, time.Now()
	return false
}

// micWorks: after a failure, sound for this long means the microphone is back.
func (v *voiceSat) micWorks(mic string, long time.Duration) {
	if v.micFails == 0 || time.Since(v.micGot) <= long {
		return
	}
	v.micFails = 0
	logf("Voice assistant: microphone %s works again", mic)
	v.mu.Lock()
	v.errText, v.errEn = "", ""
	v.mu.Unlock()
	v.a.emit("voice", nil)
}

// micPause: too soon after a failed recording for the next one. Who pressed the button waits only the shortest pause.
func (v *voiceSat) micPause() bool {
	if v.micStuck != nil {
		select {
		case <-v.micStuck:
			v.micStuck = nil
		default:
			return true
		}
	}
	if v.micFails == 0 {
		return false
	}
	pause := micRetry
	if !v.sendNow() {
		pause = min(micRetry<<min(v.micFails-1, 5), 20*micRetry)
	}
	return time.Since(v.micFailed) < pause
}

// stillWanted: die Aufnahme für w, die auf words hört, soll weiterlaufen.
func (v *voiceSat) stillWanted(w voiceLink, words []string) bool {
	cur, want := v.micWanted()
	return want && cur == w && !v.stale(words)
}

// level: Pegel der laufenden Aufnahme (ok = frisch, höchstens 1 s alt).
func (v *voiceSat) level() (rms, peak float64, ok bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.micOn || time.Since(v.lvlAt) > time.Second {
		return 0, 0, false
	}
	return v.lvlRMS, v.lvlPeak, true
}

// voiceScene: Leuchtring während einer Unterhaltung (Cortana-Blau 27,80,180).
func (a *app) voiceScene(now time.Time, fr *ringFrame) bool {
	if a.voice == nil {
		return false
	}
	st := a.voice.Status().State
	base := [3]float64{27, 80, 180}
	t := float64(now.UnixNano()%int64(4*time.Second)) / float64(4*time.Second)
	switch st {
	case "listening":
		k := 0.55 + 0.45*math.Sin(2*math.Pi*t*2)
		for i := range fr {
			fr[i] = [3]byte{byte(base[0] * k), byte(base[1] * k), byte(base[2] * k)}
		}
	case "thinking":
		head := int(t*float64(vizLEDs)*2) % vizLEDs
		for i := range fr {
			d := (i - head + vizLEDs) % vizLEDs
			k := math.Max(0.08, 1-float64(d)*0.3)
			fr[i] = [3]byte{byte(base[0] * k), byte(base[1] * k), byte(base[2] * k)}
		}
	case "speaking":
		for i := range fr {
			fr[i] = [3]byte{byte(base[0] * 0.8), byte(base[1] * 0.8), byte(base[2] * 0.8)}
		}
	default:
		return false
	}
	return true
}

// streaming: das Mikrofon schickt gerade Ton an Home Assistant (nicht: hört nur auf dem Gerät auf das Wort).
func (v *voiceSat) streaming() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.micOn && !v.local
}

// micColor: Mikrofon-LED, gedämpftes Cortana-Blau.
var micColor = [3]byte{11, 32, 72}

// micOffColor: the same LED, dim red, while the microphone is off.
var micOffColor = [3]byte{72, 0, 0}

// micLED: what the microphone LED shows right now.
func (a *app) micLED() (c [3]byte, on bool) {
	if a.voice == nil {
		return c, false
	}
	if v := a.voice.settings(); v.Enabled && v.Muted {
		return micOffColor, true
	}
	return micColor, a.voice.streaming()
}

// micRing setzt über jedes Bild des Rings die Mikrofon-LED (Start-LED, Viz.Rotate), solange das Mikrofon streamt:
// im Modus wake also dauernd, solange Home Assistant verbunden und das Mikrofon an ist.
type micRing struct {
	w ringWriter
	a *app
}

func (m micRing) Write(f *ringFrame) error {
	c, on := m.a.micLED()
	if !on {
		return m.w.Write(f)
	}
	out := *f
	i := (m.a.st.Viz().Rotate%vizLEDs + vizLEDs) % vizLEDs
	out[i] = c
	return m.w.Write(&out)
}

// micScene: Mikrofon streamt oder ist aus, aber Visualizer oder statischer Ring zeigen nichts: dunkler Ring, micRing setzt die LED.
func (a *app) micScene(now time.Time, fr *ringFrame) bool {
	if _, on := a.micLED(); !on {
		return false
	}
	set := a.st.Viz()
	_, muted, _ := a.vol.Get()
	if set.Mode == "static" || (set.Mode != "off" && !muted && a.viz.playing.Load()) {
		return false
	}
	*fr = ringFrame{}
	return true
}

// check setzt Standardwerte, hält Zahlen in Grenzen und verlangt einen schlichten ALSA-Namen.
func (v *VoiceSettings) check() error {
	v.DuckDB = clamp(v.DuckDB, 0, 40)
	if v.Mode != "button" {
		v.Mode = "local" // auch "wake" älterer Versionen (Aktivierungswort in Home Assistant, nur über Wyoming)
	}
	if wakeSensitivity(v.WakeSens) < 0 {
		v.WakeSens = ""
	}
	if err := v.checkWake(); err != nil {
		return err
	}
	v.Mic = strings.TrimSpace(v.Mic)
	if v.Mic != "" && !micAllowed(v.Mic) {
		return uiErrorf("microphone: ALSA device name like afterparty_mic or plughw:2,0", "Mikrofon: ALSA-Gerätename wie afterparty_mic oder plughw:2,0")
	}
	return nil
}

// ready: eingeschaltet und mit Mikrofon.
func (v *voiceSat) ready(set VoiceSettings) bool { return set.Enabled && set.Mic != "" }
