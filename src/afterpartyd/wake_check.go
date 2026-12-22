package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"afterparty/wakeword"
)

// Prüfung eines fremden Modells (vom Besitzer, aus Home Assistant oder einem Link), bevor der Dienst es lädt: in einem
// eigenen Prozess (afterpartyd -wake-check <Verzeichnis> <Name>) mit Grenzen für Adressraum und Rechenzeit, Frist und
// niedriger Priorität. Ein Modell, das den Prozess sprengt, trifft nur ihn. Geprüft: Beschreibung, Laden mit den
// Grenzen des Laders, Stille, fremde Sprache und Rauschen ohne Treffer, Zeit je Modellschritt.

// wakeCheck: Ergebnis (auch als Prüfvermerk <name>.ok neben dem Modell, mit Prüfsumme und Version des Dienstes).
type wakeCheck struct {
	OK        bool     `json:"ok"`
	Phrase    string   `json:"phrase,omitempty"`
	Languages []string `json:"languages,omitempty"`
	Cutoff    float64  `json:"cutoff,omitempty"`
	Window    int      `json:"window,omitempty"`
	Size      int      `json:"size,omitempty"`
	SHA256    string   `json:"sha256,omitempty"`
	MsPerStep float64  `json:"msPerStep,omitempty"`
	Version   string   `json:"version,omitempty"`
	Error     string   `json:"error,omitempty"`
	ErrorDe   string   `json:"errorDe,omitempty"`
}

// Grenzen der Beschreibung (Tater-Modelle haben Schwellen ab 0,08 und Fenster 3, ESPHome 0,9-0,97 und 5).
const (
	wakeJSONMax   = 8 << 10
	wakeCutoffMin = 0.01
	wakeCutoffMax = 0.995
	wakeWindowMax = 20
	wakePhraseMax = 40
)

// wakeCheckTimeout: Frist der Prüfung (Tests kürzer).
var wakeCheckTimeout = 15 * time.Second

// wakeStepMax: höchste Zeit je Modellschritt (ein Schritt je 20-30 ms; bei 3 ms höchstens ein Zehntel eines Kerns).
var wakeStepMax = 3 * time.Millisecond

type wakeManifest struct {
	Type     string   `json:"type"`
	WakeWord string   `json:"wake_word"`
	Author   string   `json:"author"`
	Website  string   `json:"website"`
	Version  int      `json:"version"`
	Langs    []string `json:"trained_languages"`
	Micro    struct {
		Cutoff float64 `json:"probability_cutoff"`
		Window int     `json:"sliding_window_size"`
		Step   int     `json:"feature_step_size"`
	} `json:"micro"`
}

// Untergrenze für eigene Modelle (Messung in FORK_NOTES.md, "Wake word settings (measured)"): Die eingebauten Modelle blieben
// über 21,6 Stunden Sprache, Musik und Geräusche erst ab Schwelle 0,95 mit Fenster 5 ohne falschen Treffer; ein
// eigenes Modell mit 0,6 und Fenster 3 schlug gut siebenmal je Stunde an. Empfohlen: die Werte der eingebauten.
const (
	wakeFloorCutoff = 0.95
	wakeFloorWindow = 5
	wakeRecCutoff   = 0.97
	wakeRecWindow   = 5
)

// wakeLoose: Warnung, wenn Schwelle oder Fenster lockerer als die Untergrenze sind (sonst leer). Das Modell bleibt
// verwendbar; der Besitzer entscheidet.
func wakeLoose(cutoff float64, window int) (en, de string) {
	if cutoff <= 0 || cutoff >= wakeFloorCutoff && window >= wakeFloorWindow { // ohne Prüfvermerk keine Werte
		return "", ""
	}
	comma := func(f float64) string { return strings.Replace(fmt.Sprintf("%.2f", f), ".", ",", 1) }
	en = fmt.Sprintf("cutoff %.2f with window %d is looser than %.2f with %d: this model will likely wake on ordinary "+
		"speech and noise. Recommended: cutoff %.2f, window %d (upload it again with these values)",
		cutoff, window, wakeFloorCutoff, wakeFloorWindow, wakeRecCutoff, wakeRecWindow)
	de = fmt.Sprintf("Schwelle %s mit Fenster %d ist lockerer als %s mit %d: Das Modell wacht wahrscheinlich bei "+
		"gewöhnlicher Sprache und Geräuschen auf. Empfohlen: Schwelle %s, Fenster %d (mit diesen Werten erneut hochladen)",
		comma(cutoff), window, comma(wakeFloorCutoff), wakeFloorWindow, comma(wakeRecCutoff), wakeRecWindow)
	return en, de
}

func checkFail(en, de string) wakeCheck { return wakeCheck{Error: en, ErrorDe: de} }

// readWakeManifest: Beschreibung lesen und in den Grenzen prüfen.
func readWakeManifest(b []byte) (wakeManifest, *wakeCheck) {
	var m wakeManifest
	if len(b) > wakeJSONMax {
		c := checkFail("description larger than 8 KB", "Beschreibung größer als 8 KB")
		return m, &c
	}
	if err := json.Unmarshal(b, &m); err != nil {
		c := checkFail("description is not valid JSON: "+err.Error(), "Beschreibung ist kein gültiges JSON: "+err.Error())
		return m, &c
	}
	switch {
	case m.Type != "micro" || m.Version != 2:
		c := checkFail("not a microWakeWord v2 model (type micro, version 2)", "kein microWakeWord-v2-Modell (type micro, version 2)")
		return m, &c
	case m.Micro.Step != 0 && m.Micro.Step != 10:
		c := checkFail("feature step size must be 10 ms", "Merkmalsschritt muss 10 ms sein")
		return m, &c
	case m.Micro.Cutoff < wakeCutoffMin || m.Micro.Cutoff > wakeCutoffMax || m.Micro.Window < 1 || m.Micro.Window > wakeWindowMax:
		c := checkFail("probability cutoff or sliding window out of range", "Schwelle oder Fenster außerhalb der Grenzen")
		return m, &c
	case !wakePhraseOK(m.WakeWord):
		c := checkFail("wake word phrase must be 1 to 40 printable characters", "Aktivierungswort: 1 bis 40 druckbare Zeichen")
		return m, &c
	}
	return m, nil
}

func wakePhraseOK(p string) bool {
	n := len([]rune(p))
	return n >= 1 && n <= wakePhraseMax && strings.TrimSpace(p) == p &&
		strings.IndexFunc(p, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

// checkWakeFiles: die eigentliche Prüfung (im Kindprozess).
func checkWakeFiles(dir, name string) wakeCheck {
	jb, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		return checkFail("description missing", "Beschreibung fehlt")
	}
	m, bad := readWakeManifest(jb)
	if bad != nil {
		return *bad
	}
	raw, err := os.ReadFile(filepath.Join(dir, name+".tflite"))
	if err != nil {
		return checkFail("model file missing", "Modelldatei fehlt")
	}
	d, err := wakeword.NewDetector(name, raw, m.Micro.Cutoff, m.Micro.Window)
	if err != nil {
		var le *wakeword.LimitError
		if errors.As(err, &le) {
			return checkFail("model too large: "+le.Error(), "Modell zu groß: "+le.Error())
		}
		return checkFail("model does not load: "+err.Error(), "Modell lädt nicht: "+err.Error())
	}
	if c := negativeAudio(d); c != nil {
		return *c
	}
	ms := stepTime(raw)
	if time.Duration(ms*float64(time.Millisecond)) > wakeStepMax {
		return checkFail("model too slow: "+strconv.FormatFloat(ms, 'f', 1, 64)+" ms per step",
			"Modell zu langsam: "+strconv.FormatFloat(ms, 'f', 1, 64)+" ms je Schritt")
	}
	sum := sha256.Sum256(raw)
	return wakeCheck{OK: true, Phrase: m.WakeWord, Languages: m.Langs, Cutoff: m.Micro.Cutoff, Window: m.Micro.Window,
		Size: len(raw), SHA256: hex.EncodeToString(sum[:]), MsPerStep: ms}
}

// negativeAudio: Stille, fremde Sprache und Rauschen dürfen nicht anschlagen (ein Modell, das auf alles anspricht,
// schickte immer wieder Ton an Home Assistant).
func negativeAudio(d *wakeword.Detector) *wakeCheck {
	noise := make([]int16, 3*wakeword.SampleRate)
	r := rand.New(rand.NewSource(1))
	for i := range noise {
		noise[i] = int16(r.Intn(6001) - 3000)
	}
	for _, s := range [][]int16{make([]int16, 2*wakeword.SampleRate), wakeword.NegativeSpeech(), noise} {
		d.Reset()
		hit, err := d.Feed(s)
		if err != nil {
			c := checkFail("model does not run: "+err.Error(), "Modell läuft nicht: "+err.Error())
			return &c
		}
		if hit {
			c := checkFail("model fires on silence, other speech or noise", "Modell schlägt bei Stille, fremder Sprache oder Rauschen an")
			return &c
		}
	}
	return nil
}

// stepTime: Millisekunden je Modellschritt (300 Schritte, nach einem zum Aufwärmen).
func stepTime(raw []byte) float64 {
	m, err := wakeword.Load(raw)
	if err != nil {
		return 0
	}
	in := make([]int8, m.Stride()*wakeword.Channels)
	m.Invoke(in)
	t := time.Now()
	for range 300 {
		m.Invoke(in)
	}
	return float64(time.Since(t).Microseconds()) / 300 / 1000
}

// wakeCheckChild: Einstieg des Kindprozesses. Grenzen zuerst, dann die Prüfung; das Ergebnis als JSON auf stdout.
func wakeCheckChild(dir, name string) int {
	limitSelf()
	b, _ := json.Marshal(checkWakeFiles(dir, name))
	os.Stdout.Write(append(b, '\n'))
	return 0
}

// limitSelf: Adressraum (der eigene beim Start plus Spielraum; 64-Bit-Go reserviert Adressraum in großen Stücken),
// Rechenzeit 10 s, Speicherziel 48 MB, niedrige Priorität.
func limitSelf() {
	room := uint64(128 << 20)
	if strconv.IntSize == 64 {
		room = 1 << 30
	}
	if vm := vmSize(); vm > 0 {
		syscall.Setrlimit(syscall.RLIMIT_AS, &syscall.Rlimit{Cur: vm + room, Max: vm + room})
	}
	syscall.Setrlimit(syscall.RLIMIT_CPU, &syscall.Rlimit{Cur: 10, Max: 10})
	syscall.Setpriority(syscall.PRIO_PROCESS, 0, 10)
	debug.SetMemoryLimit(48 << 20)
	runtime.GOMAXPROCS(1)
}

func vmSize() uint64 {
	b, _ := os.ReadFile("/proc/self/status")
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "VmSize:" {
			kb, _ := strconv.ParseUint(f[1], 10, 64)
			return kb << 10
		}
	}
	return 0
}

// wakeCheckCmd: Kindprozess für die Prüfung (in Tests durch das Testprogramm ersetzt).
var wakeCheckCmd = func(ctx context.Context, dir, name string) *exec.Cmd {
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	return exec.CommandContext(ctx, exe, "-wake-check", dir, name)
}

// runWakeCheck: Prüfung im Kindprozess; ein Absturz, das Überschreiten der Grenzen oder der Frist ergibt eine
// Ablehnung, nie einen Fehler im Dienst.
func runWakeCheck(dir, name string) wakeCheck {
	ctx, cancel := context.WithTimeout(context.Background(), wakeCheckTimeout)
	defer cancel()
	cmd := wakeCheckCmd(ctx, dir, name)
	var out bytes.Buffer
	cmd.Stdout = &limitedBuffer{b: &out, max: 64 << 10}
	err := cmd.Run()
	var c wakeCheck
	if jerr := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &c); err != nil || jerr != nil {
		why := "the check stopped"
		if ctx.Err() != nil {
			why = "the check took longer than 15 s"
		} else if err != nil {
			why += " (" + err.Error() + ")"
		}
		return checkFail("model rejected: "+why+", the model probably needs too much memory or time",
			"Modell abgelehnt: die Prüfung brach ab, das Modell braucht vermutlich zu viel Speicher oder Zeit")
	}
	return c
}

type limitedBuffer struct {
	b   *bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if room := l.max - l.b.Len(); room > 0 {
		l.b.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}
