package main

import (
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"afterparty/wakeword"
)

// Probe eines Aktivierungsworts in der Weboberfläche: 20 s hört das Mikrofon nur auf dieses Wort, die Weboberfläche
// zeigt den Wert des Modells laufend (Status, höchstens viermal je Sekunde) und zählt die Treffer. Ein Treffer
// startet keinen Assistenten, nur den kurzen Klang.
// Testmodus (StartWakeTestMode, POST /api/voice/wake-test): dasselbe für bis zu zwei Wörter und bis zu 2 h, Klang nur
// auf Wunsch. Für Fehlalarm-Messungen, etwa mit Sprache aus dem Lautsprecher selbst: ein Treffer wird gezählt und
// protokolliert, aber nie an Home Assistant gemeldet (dort könnte er Geräte schalten). Endet von selbst.

const (
	wakeTestTime    = 20 * time.Second
	wakeTestModeMax = 2 * time.Hour
	wakeTestWords   = 2 // wie die Plätze in Home Assistant
)

type wakeTest struct {
	mu      sync.Mutex
	names   []string
	chime   bool
	until   time.Time
	level   float64 // letzter Wert (0..1, Mittel über das Fenster; bei mehreren Wörtern der höchste)
	peak    float64
	hits    int
	perWord map[string]int
	emitted time.Time
}

type wakeTestStatus struct {
	Name    string         `json:"name"` // erstes Wort (Probe)
	Words   []string       `json:"words"`
	Level   float64        `json:"level"`
	Peak    float64        `json:"peak"`
	Hits    int            `json:"hits"`
	PerWord map[string]int `json:"perWord"`
	Chime   bool           `json:"chime"`
	Cutoff  float64        `json:"cutoff"`
	Left    int            `json:"left"` // Sekunden
}

// StartWakeTest: Probe starten (ersetzt eine laufende); braucht verbundenes Home Assistant (sonst läuft kein
// Mikrofon) und ein verwendbares Modell.
func (v *voiceSat) StartWakeTest(name string) error {
	if err := v.startWakeTest([]string{name}, wakeTestTime, true); err != nil {
		return err
	}
	logf("Voice assistant: testing wake word %s for 20 s", name)
	return nil
}

// StartWakeTestMode: Testmodus für words (1 bis 2 verschiedene) über d (1 min bis 2 h).
func (v *voiceSat) StartWakeTestMode(words []string, d time.Duration, chime bool) error {
	if len(words) == 0 || len(words) > wakeTestWords || len(slices.Compact(slices.Sorted(slices.Values(words)))) != len(words) {
		return uiErrorf("wake test: one or two different wake words", "Testmodus: ein oder zwei verschiedene Aktivierungswörter")
	}
	if d < time.Minute || d > wakeTestModeMax {
		return uiErrorf("wake test: 1 to 120 minutes", "Testmodus: 1 bis 120 Minuten")
	}
	if err := v.startWakeTest(words, d, chime); err != nil {
		return err
	}
	logf("Voice assistant: wake test mode for %v, %d min: detections are counted, nothing goes to Home Assistant",
		words, int(d.Minutes()))
	return nil
}

// StopWakeTest: Probe oder Testmodus beenden (ohne laufende: nichts).
func (v *voiceSat) StopWakeTest() {
	if t := v.test.Swap(nil); t != nil {
		t.mu.Lock()
		logf("Voice assistant: wake test ended, %d detections %v", t.hits, t.perWord)
		t.mu.Unlock()
		v.a.emit("voice", nil)
		v.wake()
	}
}

func (v *voiceSat) startWakeTest(words []string, d time.Duration, chime bool) error {
	set := v.settings()
	for _, name := range words {
		if !slices.ContainsFunc(wakeModels(set.HiddenWakeWords, v.a.version), byName(name)) {
			return uiErrorf("wake word %s is not usable", "Aktivierungswort %s ist nicht verwendbar", name)
		}
	}
	v.mu.Lock()
	ok := v.active != nil && v.ready(set) && !set.Muted
	v.mu.Unlock()
	if !ok {
		return uiErrorf("the test needs the voice assistant on, the microphone on and Home Assistant connected",
			"die Probe braucht den Sprachassistenten an, das Mikrofon an und Home Assistant verbunden")
	}
	t := &wakeTest{names: slices.Clone(words), chime: chime, until: time.Now().Add(d), perWord: map[string]int{}}
	v.test.Store(t)
	v.wake()
	time.AfterFunc(d+100*time.Millisecond, func() {
		if v.test.CompareAndSwap(t, nil) {
			t.mu.Lock()
			logf("Voice assistant: wake test ended, %d detections %v", t.hits, t.perWord)
			t.mu.Unlock()
		}
		v.a.emit("voice", nil)
		v.wake()
	})
	return nil
}

// testing: laufende Probe (nil: keine).
func (v *voiceSat) testing() *wakeTest {
	t := v.test.Load()
	if t == nil || time.Now().After(t.until) {
		return nil
	}
	return t
}

func (v *voiceSat) wakeTestStatus() *wakeTestStatus {
	t := v.testing()
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	st := &wakeTestStatus{Name: t.names[0], Words: slices.Clone(t.names), Level: t.level, Peak: t.peak, Hits: t.hits,
		PerWord: maps.Clone(t.perWord), Chime: t.chime, Left: int(time.Until(t.until).Seconds() + 0.5)}
	set := v.settings()
	if i := slices.IndexFunc(wakeModels(set.HiddenWakeWords, v.a.version), byName(t.names[0])); i >= 0 {
		st.Cutoff = wakeModels(set.HiddenWakeWords, v.a.version)[i].cutoffAt(set.WakeSens)
	}
	return st
}

// testHeard: Ergebnis eines Blocks während der Probe.
func (v *voiceSat) testHeard(t *wakeTest, grp *wakeword.Group, hit *wakeword.Detector) {
	t.mu.Lock()
	if len(grp.Dets) > 0 {
		t.level = 0
		for _, d := range grp.Dets {
			t.level = max(t.level, d.Last)
		}
		t.peak = max(t.peak, t.level)
	}
	if hit != nil {
		t.hits++
		t.perWord[hit.Name]++
		t.level = 1
	}
	chime := t.chime
	send := hit != nil || time.Since(t.emitted) > 250*time.Millisecond
	if send {
		t.emitted = time.Now()
	}
	t.mu.Unlock()
	if hit != nil {
		logf("Voice assistant: wake word test heard %s", hit.Name)
		if chime {
			go v.chime()
		}
	}
	if send {
		v.a.emit("voice", nil)
	}
}

// wakeTestRequest: POST /api/voice/wake-test {"words": [...], "minutes": N, "chime": false} startet den Testmodus,
// DELETE beendet ihn.
func (a *app) wakeTestRequest(r *http.Request) error {
	if a.voice == nil {
		return uiErrorf("voice assistant not set up", "Sprachassistent nicht eingerichtet")
	}
	switch r.Method {
	case http.MethodDelete:
		a.voice.StopWakeTest()
		return nil
	case http.MethodPost:
		var req struct {
			Words   []string `json:"words"`
			Minutes int      `json:"minutes"`
			Chime   bool     `json:"chime"`
		}
		if err := decode(r, &req); err != nil {
			return err
		}
		return a.voice.StartWakeTestMode(req.Words, time.Duration(req.Minutes)*time.Minute, req.Chime)
	}
	return uiErrorf("POST or DELETE", "POST oder DELETE")
}
