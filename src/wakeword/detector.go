package wakeword

import (
	"errors"
	"fmt"
	"math"
)

// Invoke rechnet einen Modellschritt (Merkmale mehrerer 10-ms-Schritte, int8) und liefert die Wahrscheinlichkeit
// als 0..255.
func (m *Model) Invoke(in []int8) (p uint8, err error) {
	defer func() { // letzte Sicherung: ein Fehler im Modell darf den Dienst nicht beenden
		if r := recover(); r != nil {
			p, err = 0, errModel
		}
	}()
	g := m.g[0]
	it, ot := g.t[g.in[0]], g.t[g.out[0]]
	if len(in) != len(it.i8) {
		return 0, errors.New("falsche Eingabegröße")
	}
	copy(it.i8, in)
	if err := m.run(g); err != nil {
		return 0, err
	}
	if ot.typ == typeUint8 {
		return ot.u8[0], nil
	}
	return uint8(int32(ot.i8[0]) + 128), nil
}

// Reset setzt den Zustand der Streaming-Schichten zurück.
func (m *Model) Reset() { m.initDone = false; clear(m.vars) }

// Stride: 10-ms-Schritte je Modellaufruf.
func (m *Model) Stride() int {
	s := m.g[0].t[m.g[0].in[0]].shape
	if len(s) < 3 {
		return 1
	}
	return s[1]
}

// quantizeFeature rechnet einen Merkmalswert des Frontends in die int8-Eingabe des Modells um (wie pymicro-wakeword:
// Wert/25,6, dann Skala und Nullpunkt der Eingabe, gerundet auf die nächste gerade Zahl bei ,5).
func (m *Model) quantizeFeature(v uint16) int8 {
	it := m.g[0].t[m.g[0].in[0]]
	q := math.RoundToEven(float64(v)*0.0390625/float64(it.scale[0]) + float64(it.zp[0]))
	return int8(min(max(q, -128), 127))
}

// Detector: Frontend, Modell und Entscheidung wie microWakeWord in ESPHome (streaming_model.cpp): Summe der letzten
// Fenster-Wahrscheinlichkeiten (uint8) über Schwelle*Fenster, mit der Schwelle als int(cutoff*255). Nach dem Start und
// nach einem Treffer wird das Fenster geleert, und 100 Merkmalsschritte (1 s) zählen nicht; diese Pause läuft nur,
// solange die Wahrscheinlichkeit unter der Schwelle liegt, damit ein Wort nur einmal zählt.
type Detector struct {
	Name    string
	fe      *Frontend
	m       *Model
	cutoffQ uint8
	cutoff  float64
	window  int
	feats   []int8
	probs   []uint8 // Ring der letzten Wahrscheinlichkeiten
	last    int     // Index des neuesten Werts
	ignore  int     // < 0: Pause nach Start oder Treffer
	Last    float64 // letztes Mittel (0..1), für Messungen
	HitP    float64 // Mittel (0..1) beim letzten Treffer, fürs Protokoll
	peak    float64 // highest mean since TakePeak
}

// Limits for a more sensitive wake word, as Home Assistant Voice sets them for Hey Jarvis (false wakes per hour on the
// Dinner Party Corpus, measured there: 0.94 and 1.5; 0.56 at the model's own 0.97). wakeword-check tries the lowest one.
const (
	CutoffModerate = 0.92
	CutoffVery     = 0.83
)

// minSlices: Pause in Merkmalsschritten (MIN_SLICES_BEFORE_DETECTION in ESPHome).
const minSlices = 100

func NewDetector(name string, model []byte, cutoff float64, window int) (*Detector, error) {
	m, err := Load(model)
	if err != nil {
		return nil, err
	}
	if cutoff <= 0 || cutoff >= 1 || window < 1 || window > 100 {
		return nil, errors.New("Schwelle oder Fenster ungültig")
	}
	d := &Detector{Name: name, fe: NewFrontend(), m: m, cutoffQ: uint8(cutoff * 255), cutoff: cutoff, window: window}
	d.resetProbs()
	return d, nil
}

// Setting: Schwelle und Fenster, mit denen der Erkenner entscheidet.
func (d *Detector) Setting() (cutoff float64, window int) { return d.cutoff, d.window }

// TakePeak: the highest window mean (0..1) since the last call, for the log.
func (d *Detector) TakePeak() float64 {
	p := d.peak
	d.peak = 0
	return p
}

// Reset: alles von vorn (Frontend, Zustand des Modells, Fenster, Pause).
func (d *Detector) Reset() {
	d.fe.Reset()
	d.resetModel()
}

// resetModel: Modell, Merkmale, Fenster und Pause von vorn, das Frontend nicht (in einer Gruppe geteilt).
func (d *Detector) resetModel() {
	d.m.Reset()
	d.feats = d.feats[:0]
	d.resetProbs()
}

func (d *Detector) resetProbs() {
	if len(d.probs) != d.window {
		d.probs = make([]uint8, d.window)
	}
	clear(d.probs)
	d.ignore, d.Last = -minSlices, 0
}

// Feed verarbeitet Samples (16 kHz, mono); true, wenn das Wort erkannt wurde.
func (d *Detector) Feed(s []int16) (bool, error) {
	hit := false
	for len(s) > 0 {
		feat, n := d.fe.Process(s)
		s = s[n:]
		if feat == nil {
			continue
		}
		ok, err := d.step(feat)
		if err != nil {
			return false, err
		}
		hit = hit || ok
	}
	return hit, nil
}

// step: ein Merkmalsvektor des Frontends (10 ms); alle Stride Schritte ein Modellaufruf.
func (d *Detector) step(feat []uint16) (bool, error) {
	for _, v := range feat {
		d.feats = append(d.feats, d.m.quantizeFeature(v))
	}
	var p uint8
	fresh := len(d.feats) >= d.m.Stride()*Channels
	if fresh {
		var err error
		p, err = d.m.Invoke(d.feats)
		d.feats = d.feats[:0]
		if err != nil {
			return false, err
		}
	}
	return d.decide(p, fresh), nil
}

// Group: mehrere Erkenner an einem Frontend (die Merkmale hängen nicht vom Modell ab), z. B. die zwei
// Aktivierungswörter von Home Assistant. Fällt ein Wort, beginnen die anderen von vorn, damit derselbe Ruf nicht
// noch einmal zählt.
type Group struct {
	fe   *Frontend
	Dets []*Detector
}

func NewGroup(ds ...*Detector) *Group {
	return &Group{fe: NewFrontend(), Dets: ds}
}

// Reset: Frontend und alle Erkenner von vorn.
func (g *Group) Reset() {
	g.fe.Reset()
	for _, d := range g.Dets {
		d.resetModel()
	}
}

// Feed: Samples an alle; der erste Erkenner (in ihrer Reihenfolge), der in diesem Block anschlug, sonst nil. Ein
// Fehler eines Modells hält die anderen nicht an; gemeldet wird der erste.
func (g *Group) Feed(s []int16) (*Detector, error) {
	var hit *Detector
	var first error
	for len(s) > 0 {
		feat, n := g.fe.Process(s)
		s = s[n:]
		if feat == nil {
			continue
		}
		for _, d := range g.Dets {
			ok, err := d.step(feat)
			if err != nil && first == nil {
				first = fmt.Errorf("%s: %w", d.Name, err)
			}
			if ok && hit == nil {
				hit = d
			}
		}
	}
	if hit != nil {
		for _, d := range g.Dets {
			if d != hit {
				d.resetModel()
			}
		}
	}
	return hit, first
}

// decide: ein Merkmalsschritt; fresh, wenn das Modell dabei einen neuen Wert p geliefert hat.
func (d *Detector) decide(p uint8, fresh bool) bool {
	if fresh {
		d.last = (d.last + 1) % d.window
		d.probs[d.last] = p
	}
	if d.probs[d.last] < d.cutoffQ {
		d.ignore = min(d.ignore+1, 0)
	}
	sum := 0
	for _, q := range d.probs {
		sum += int(q)
	}
	d.Last = float64(sum) / float64(d.window) / 255
	d.peak = max(d.peak, d.Last)
	if d.ignore < 0 || sum <= int(d.cutoffQ)*d.window {
		return false
	}
	d.HitP = d.Last
	d.resetProbs()
	return true
}
