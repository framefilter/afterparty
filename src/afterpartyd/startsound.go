package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"afterparty/esphomeapi"
)

// Startklang der Hersteller-Software (audio-ui, "system booting"). Das gerootete Image des Invoke hat ihn durch eine
// gesprochene Warnung ersetzt ("This firmware is intended only for developers and is unsafe for normal use"), die bei
// jedem Einschalten kam. Einstellung: chime (Vorgabe: ein kurzer Klang derselben Software), original (die Warnung),
// off (Stille), own (eigener Klang aus "Klänge"). Umgesetzt als ersetzter Hersteller-Klang (sounds.go): der Zustand
// steht allein in sounds/vendor.map, der Hook hängt ihn beim Start ein, bevor er die Hersteller-Dienste neu startet.
// Der leise Start (target.sh) liegt darüber und geht vor: solange er läuft, wird nur vendor.map geschrieben und erst
// danach eingehängt.

const (
	startChime    = "chime"
	startOriginal = "original"
	startOff      = "off"
	startOwn      = "own"

	startChimeFile = "start-chime.wav"
	startOffFile   = "start-off.wav"
	startChosen    = "start.chosen" // Merker: Vorgabe einmal gesetzt, danach gilt die Wahl
)

// startSoundSpec: Startklang des Ziels und der Klang für "chime": ein Ausschnitt (From bis To in Sekunden, To 0 = bis
// zum Ende) einer Datei der Hersteller-Software, am Ende über Fade Sekunden ausgeblendet und um GainDB angehoben.
type startSoundSpec struct {
	Path           string
	Chime          string
	From, To, Fade float64
	GainDB         float64
}

// startQuietPoll: wie oft nach dem Ende des leisen Starts gesehen wird (Tests kürzer).
var startQuietPoll = 10 * time.Second

// StartSound: gültige Einstellung, aus vendor.map gelesen ("" ohne Startklang am Ziel).
func (s *soundStore) StartSound() string {
	if hw.StartSound == nil {
		return ""
	}
	switch s.readMap()[hw.StartSound.Path] {
	case "":
		return startOriginal
	case startChimeFile:
		return startChime
	case startOffFile:
		return startOff
	}
	return startOwn
}

// ownStart: eigener Klang aus "Klänge" vorhanden (bleibt liegen, wenn gerade ein anderer gilt).
func (s *soundStore) ownStart() bool {
	return hw.StartSound != nil && exists(filepath.Join(soundDir(), vendorFile(hw.StartSound.Path)))
}

// SetStartSound: Einstellung ändern (Weboberfläche, Home Assistant).
func (s *soundStore) SetStartSound(v string) error {
	sp := hw.StartSound
	if sp == nil {
		return uiErrorf("this speaker has no start sound", "dieser Lautsprecher hat keinen Startklang")
	}
	file := ""
	switch v {
	case startOriginal:
	case startChime, startOff:
		file = map[string]string{startChime: startChimeFile, startOff: startOffFile}[v]
		if err := writeStartFile(sp, v, filepath.Join(soundDir(), file)); err != nil {
			return err
		}
	case startOwn:
		if !s.ownStart() {
			return uiErrorf("no own start sound: upload one under Sounds first", "kein eigener Startklang: erst unter Klänge hochladen")
		}
		file = vendorFile(sp.Path)
	default:
		return uiErrorf("start sound: chime, original, off or own", "Startklang: chime, original, off oder own")
	}
	m := s.readMap()
	if file == "" {
		delete(m, sp.Path)
	} else {
		m[sp.Path] = file
	}
	if err := s.writeMap(m); err != nil {
		return err
	}
	os.WriteFile(filepath.Join(soundDir(), startChosen), nil, 0o644)
	logf("Start-up sound: %s", v)
	if s.quietStart() {
		logf("Start-up sound: applied once the quiet start is over")
		go s.afterQuietStart()
		return nil
	}
	return s.remountStart()
}

// writeStartFile: Gong bzw. Stille im Format des Originals (das bleibt auch unter einem Ersatz gleich).
func writeStartFile(sp *startSoundSpec, v, dst string) error {
	b, err := os.ReadFile(sp.Path)
	if err != nil {
		return err
	}
	orig, err := parseWAV(b)
	if err != nil {
		return err
	}
	f := pcmFormat{Rate: orig.Rate, Channels: orig.Channels, Bits: 16}
	out := pcmData{pcmFormat: f, frames: make([][]float64, f.Channels)}
	if v == startOff {
		for c := range out.frames {
			out.frames[c] = make([]float64, f.Rate/2)
		}
	} else {
		c, err := os.ReadFile(sp.Chime)
		if err != nil {
			return err
		}
		d, err := parseWAV(c)
		if err != nil {
			return err
		}
		out = d.excerpt(sp.From, sp.To, sp.Fade, sp.GainDB).convert(f)
	}
	os.MkdirAll(filepath.Dir(dst), 0o755)
	if err := os.WriteFile(dst+".new", out.wav(), 0o644); err != nil {
		return err
	}
	return os.Rename(dst+".new", dst)
}

// excerpt: Ausschnitt von from bis to (Sekunden; to 0 = Ende), die letzten fade Sekunden linear ausgeblendet, um gainDB
// verstärkt (begrenzt auf ±1).
func (p pcmData) excerpt(from, to, fade, gainDB float64) pcmData {
	out := pcmData{pcmFormat: p.pcmFormat, frames: make([][]float64, len(p.frames))}
	g := math.Pow(10, gainDB/20)
	for c, ch := range p.frames {
		a, b := min(int(from*float64(p.Rate)), len(ch)), len(ch)
		if to > 0 {
			b = min(int(to*float64(p.Rate)), len(ch))
		}
		seg := slices.Clone(ch[a:max(a, b)])
		n := min(int(fade*float64(p.Rate)), len(seg))
		for i := range seg {
			v := seg[i] * g
			if k := len(seg) - i; k <= n {
				v *= float64(k-1) / float64(n)
			}
			seg[i] = max(-1, min(1, v))
		}
		out.frames[c] = seg
	}
	return out
}

// quietStart: der leise Start liegt gerade über dem Startklang (target.sh: $R/afterparty-quiet/<Datei>.on).
func (s *soundStore) quietStart() bool {
	return exists(filepath.Join(runDir, "afterparty-quiet", filepath.Base(hw.StartSound.Path)+".on"))
}

func (s *soundStore) afterQuietStart() {
	for i := 0; i < 180 && s.quietStart(); i++ { // der leise Start dauert 10 Minuten
		time.Sleep(startQuietPoll)
	}
	logErr("start-up sound", s.remountStart())
}

// remountStart: alles über dem Startklang abhängen, dann die gültige Datei einhängen.
func (s *soundStore) remountStart() error {
	sp := hw.StartSound
	for i := 0; i < 3 && s.mounted(sp.Path); i++ {
		if err := s.umount(sp.Path); err != nil {
			return uiErrorf("unmount: %v", "abhängen: %v", err)
		}
	}
	if file := s.readMap()[sp.Path]; file != "" {
		if err := s.mount(filepath.Join(soundDir(), file), sp.Path); err != nil {
			return uiErrorf("mount: %v", "einhängen: %v", err)
		}
	}
	return nil
}

// defaultStartSound: beim Start. Einmal beim ersten Start mit dieser Einstellung den Gong setzen, außer es gilt schon
// ein eigener Klang; danach gilt die Wahl (auch "original"). Gilt der Gong, wird er neu erzeugt, falls ein Update ihn
// geändert hat (Ausschnitt, Lautheit).
func (s *soundStore) defaultStartSound() {
	if hw.StartSound == nil {
		return
	}
	if exists(filepath.Join(soundDir(), startChosen)) {
		if s.StartSound() == startChime {
			s.refreshChime()
		}
		return
	}
	if s.StartSound() == startOriginal {
		logErr("start-up sound", s.SetStartSound(startChime))
		return
	}
	os.MkdirAll(soundDir(), 0o755)
	os.WriteFile(filepath.Join(soundDir(), startChosen), nil, 0o644)
}

func (s *soundStore) refreshChime() {
	p := filepath.Join(soundDir(), startChimeFile)
	old, _ := os.ReadFile(p)
	if err := writeStartFile(hw.StartSound, startChime, p+".next"); err != nil {
		logErr("start-up sound", err)
		return
	}
	b, _ := os.ReadFile(p + ".next")
	if bytes.Equal(old, b) {
		os.Remove(p + ".next")
		return
	}
	if err := os.Rename(p+".next", p); err != nil {
		logErr("start-up sound", err)
		return
	}
	logf("Start-up sound: chime renewed")
	if s.quietStart() {
		go s.afterQuietStart()
		return
	}
	logErr("start-up sound", s.remountStart())
}

// ---- Home Assistant: Auswahl "Start-up sound" ----

var startSoundLabels = []struct{ v, label string }{
	{startChime, "Chime"}, {startOriginal, "Original"}, {startOff, "Off"}, {startOwn, "Own sound"},
}

func (s *esphomeSvc) startSoundEntity() espEntity {
	var opts []string
	for _, l := range startSoundLabels {
		opts = append(opts, l.label)
	}
	return espEntity{info: &esphomeapi.ListEntitiesSelectResponse{ObjectID: "start_up_sound", Key: esphomeKey("start_up_sound"),
		Name: "Start-up sound", Icon: "mdi:power-plug-outline", Options: opts, EntityCategory: esphomeapi.CategoryConfig},
		state: s.startSoundState}
}

func (s *esphomeSvc) startSoundState() esphomeapi.Message {
	st := &esphomeapi.SelectStateResponse{Key: esphomeKey("start_up_sound"), MissingState: true}
	v := s.a.sounds.StartSound()
	for _, l := range startSoundLabels {
		if l.v == v {
			st.State, st.MissingState = l.label, false
		}
	}
	return st
}

// startSoundCommand: Auswahl aus Home Assistant; true = erledigt.
func (s *esphomeSvc) startSoundCommand(m *esphomeapi.SelectCommandRequest) bool {
	if m.Key != esphomeKey("start_up_sound") {
		return false
	}
	for _, l := range startSoundLabels {
		if l.label == m.State {
			logErr("ESPHome: start-up sound", s.a.sounds.SetStartSound(l.v))
		}
	}
	s.a.emit("settings", nil)
	return true
}
