package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"afterparty/wakeword"
)

// Aktivierungswort auf dem Gerät (Modus "local"): Das Mikrofon läuft, der Ton bleibt aber auf dem Lautsprecher, bis
// das Wort erkannt ist (microWakeWord-Modell, afterparty/wakeword). Dann ein kurzer Klang, "detection" und eine
// Pipeline ab der Spracherkennung an Home Assistant, Ton bis zum erkannten Text. Home Assistant braucht dafür keinen
// eigenen Dienst für das Aktivierungswort. Stumm heißt: kein Mikrofon, keine Erkennung.

// wakeDir: eingebaute Modelle (<name>.tflite mit Beschreibung <name>.json im Format von microWakeWord), wake_store.go.
var wakeDir = filepath.Join(dataDir, "share", "wake")

// maxWakeWords: Wörter zugleich, wie die zwei Plätze in Home Assistant (wake_word, wake_word_2).
const maxWakeWords = 2

func wakeWordOf(set VoiceSettings) string {
	if set.WakeWord == "" {
		return defaultWakeWord
	}
	return set.WakeWord
}

// wakeSlots: eingestellte Wörter in der Reihenfolge der Plätze; keines bei WakeOff. Einstellungen älterer Versionen
// kennen nur wakeWord (ein Platz).
func wakeSlots(set VoiceSettings) []string {
	if set.WakeOff {
		return nil
	}
	if len(set.WakeWords) > 0 {
		return set.WakeWords[:min(len(set.WakeWords), maxWakeWords)]
	}
	return []string{wakeWordOf(set)}
}

func byName(name string) func(wakeModel) bool {
	return func(m wakeModel) bool { return m.Name == name }
}

// activeWakeWords: Wörter, auf die gehört wird. Ein Platz mit einem Wort, das nicht angeboten wird (verdeckt durch
// eines mit derselben Wortform), hört auf dessen Gewinner; ein fehlendes, kaputtes oder ausgeblendetes Wort fällt
// weg (der andere Platz hört weiter). Fallen alle weg, hört der Lautsprecher auf das erste nicht ausgeblendete Wort
// statt auf nichts: ein Lautsprecher, der still nicht mehr reagiert, führte die Leute im Raum in die Irre. Ein
// ausgeblendetes Wort ist nie Ersatz. Die Weboberfläche zeigt den Grund (wakeProblem).
func (a *app) activeWakeWords(set VoiceSettings) []string {
	slots := wakeSlots(set)
	if len(slots) == 0 {
		return nil
	}
	models := wakeModels(set.HiddenWakeWords, a.version)
	offered := wakeOffered(models)
	var out []string
	for _, id := range slots {
		if !slices.ContainsFunc(offered, byName(id)) {
			id = samePhraseWinner(models, offered, id)
		}
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if len(out) == 0 && len(offered) > 0 {
		out = []string{offered[0].Name}
	}
	return out
}

// wakeProblem: eingestellte Wörter, auf die nicht gehört wird, mit Grund (leer: keines).
func (a *app) wakeProblem(set VoiceSettings) (en, de string) {
	active := a.activeWakeWords(set)
	cat := wakeCatalog(set.HiddenWakeWords, a.version)
	for _, id := range wakeSlots(set) {
		if slices.Contains(active, id) {
			continue
		}
		why, whyDe := "not installed", "nicht installiert"
		if i := slices.IndexFunc(cat, byName(id)); i >= 0 {
			switch m := cat[i]; {
			case m.Hidden:
				why, whyDe = "hidden", "ausgeblendet"
			case m.Error != "":
				why, whyDe = m.Error, m.ErrorDe
			default:
				continue // vertreten durch eines mit derselben Wortform
			}
		}
		instead := strings.Join(active, ", ")
		if instead == "" {
			instead = "none"
		}
		return "wake word " + id + " not in use (" + why + "), listening for: " + instead,
			"Aktivierungswort " + id + " nicht in Gebrauch (" + whyDe + "), gehört wird auf: " + instead
	}
	return "", ""
}

// listenWords: Wörter, auf die das Mikrofon dauernd hört (Modus local); ohne Wort wie der Modus button.
func (v *voiceSat) listenWords(set VoiceSettings) []string {
	if t := v.testing(); t != nil {
		return t.names // Probe oder Testmodus (wake_live.go), auch in den anderen Modi
	}
	if set.Mode != "local" {
		return nil
	}
	return v.a.activeWakeWords(set)
}

// wakePhrase: gesprochene Form eines Modells ("Hey Jarvis"), sonst der Name; so heißt es auch in Home Assistant.
func (a *app) wakePhrase(name string) string {
	set := a.st.Voice()
	if i := slices.IndexFunc(wakeModels(set.HiddenWakeWords, a.version), byName(name)); i >= 0 {
		return wakeModels(set.HiddenWakeWords, a.version)[i].Phrase
	}
	return name
}

// wakeInfo: Eintrag "wake" für info (nur im Modus local mit Wort).
func (v *voiceSat) wakeInfo(set VoiceSettings) []any {
	words := v.listenWords(set)
	var models []any
	for _, m := range wakeModels(set.HiddenWakeWords, v.a.version) {
		if slices.Contains(words, m.Name) {
			models = append(models, map[string]any{"name": m.Name, "description": m.Phrase, "phrase": m.Phrase,
				"languages": m.Languages, "installed": true, "version": nil,
				"attribution": map[string]any{"name": m.Author, "url": m.Website}})
		}
	}
	if len(models) == 0 {
		return []any{}
	}
	return []any{map[string]any{"name": "afterparty-wake", "description": "microWakeWord", "installed": true,
		"version": v.a.version, "attribution": map[string]any{"name": "microWakeWord", "url": "https://github.com/kahrendt/microWakeWord"},
		"models": models}}
}

// detectors: je Wort ein Erkenner (zwischengespeichert, bis sich die Wörter ändern). Ein Wort, das sich nicht
// laden lässt, steht als Fehler da; die übrigen hören trotzdem.
func (v *voiceSat) detectors(words []string) []*wakeword.Detector {
	sens := v.settings().WakeSens
	v.mu.Lock()
	cached := v.dets
	if v.detSens != sens {
		cached = nil
	}
	v.mu.Unlock()
	var out []*wakeword.Detector
	for _, name := range words {
		if i := slices.IndexFunc(cached, func(d *wakeword.Detector) bool { return d.Name == name }); i >= 0 {
			cached[i].Reset()
			out = append(out, cached[i])
		} else if d := v.loadDetector(name, sens); d != nil {
			out = append(out, d)
		}
	}
	v.mu.Lock()
	v.dets, v.detSens = out, sens
	v.mu.Unlock()
	return out
}

// loadDetector: Modell laden (eigene mit Prüfsumme und Absturzschutz) und eine Sekunde Stille durchrechnen, bevor
// der Merker fällt: auch ein Fehler beim ersten Lauf trifft so nur dieses Modell.
func (v *voiceSat) loadDetector(name, sens string) *wakeword.Detector {
	set := v.settings()
	models := wakeModels(set.HiddenWakeWords, v.a.version)
	i := slices.IndexFunc(models, byName(name))
	if i < 0 {
		v.setErr(uiErrorf("wake word %s is not installed", "Aktivierungswort %s ist nicht installiert", name))
		return nil
	}
	m := models[i]
	b, err := readWakeModel(m)
	var d *wakeword.Detector
	if err == nil {
		done := loadingGuard(m)
		if d, err = wakeword.NewDetector(name, b, m.cutoffAt(sens), m.Window); err == nil {
			_, err = d.Feed(make([]int16, wakeword.SampleRate))
		}
		done()
	}
	if err != nil {
		v.setErr(uiErrorf("wake word %s: %v", "Aktivierungswort %s: %v", name, err))
		return nil
	}
	return d
}

// wakeSensitivities: select "Wake word sensitivity" in Home Assistant, names and limits as on Home Assistant Voice (there
// for Hey Jarvis, the same model). The lower the limit, the easier the word gets through, also by mistake.
var wakeSensitivities = []struct {
	id, name string
	cutoff   float64
}{{"", "Slightly sensitive", 1}, {"moderate", "Moderately sensitive", wakeword.CutoffModerate}, {"very", "Very sensitive", wakeword.CutoffVery}}

// wakeSensitivity: place in wakeSensitivities, -1 if unknown.
func wakeSensitivity(id string) int {
	for i, l := range wakeSensitivities {
		if l.id == id {
			return i
		}
	}
	return -1
}

// cutoffAt: the limit at this sensitivity. Only for the built-in words; an owner's own model keeps the limit it came with.
func (m wakeModel) cutoffAt(sens string) float64 {
	if i := wakeSensitivity(sens); i >= 0 && m.Source == "builtin" {
		return min(m.Cutoff, wakeSensitivities[i].cutoff)
	}
	return m.Cutoff
}

// stale: Modus oder Aktivierungswörter haben sich seit dem Start der Aufnahme geändert (neu starten). Sonst schickte
// eine Aufnahme ohne Erkenner nach dem Wechsel auf local dauernd Ton an Home Assistant.
func (v *voiceSat) stale(words []string) bool {
	set := v.settings()
	v.mu.Lock()
	sens := v.detSens
	v.mu.Unlock()
	return !slices.Equal(words, v.listenWords(set)) || len(words) > 0 && sens != set.WakeSens
}

// keepLocal: Modus local und gerade kein Ton an Home Assistant: der Block bleibt auf dem Gerät. Beim Wechsel zurück
// beginnt die Erkennung von vorn (das Wort von eben zählt nicht noch einmal).
func (v *voiceSat) keepLocal(grp *wakeword.Group) bool {
	local := grp != nil && (v.testing() != nil || !v.sendNow()) // während einer Probe auch im Modus wake
	v.mu.Lock()
	changed := v.local != local
	v.local = local
	v.mu.Unlock()
	if changed {
		if local {
			grp.Reset()
		}
		v.a.emit("voice", nil)
	}
	return local
}

// hearWake: Block an die Erkenner (Modus local, solange kein Ton an Home Assistant geht; ein Frontend für alle).
// Die Anfrage nennt das gefallene Wort, damit Home Assistant den Assistenten dieses Platzes wählt.
func (v *voiceSat) hearWake(w voiceLink, grp *wakeword.Group, buf []byte, s []int16) {
	for i := range s {
		s[i] = int16(binary.LittleEndian.Uint16(buf[2*i:]))
	}
	hit, err := grp.Feed(s)
	if err != nil {
		logf("Voice assistant: wake word %v", err)
	}
	if t := v.testing(); t != nil {
		v.testHeard(t, grp, hit)
		v.hear.skip(grp.Dets)
		return
	}
	v.hear.words(time.Now(), grp.Dets, hit)
	if hit == nil {
		return
	}
	logf("Voice assistant: wake word detected (%s; %s)", wakeHitInfo(hit), v.hear.levels())
	if v.wakeStops() {
		return
	}
	go v.chime()
	w.detected(hit.Name)
	v.listen(w, v.a.wakePhrase(hit.Name))
}

// wakeHitInfo: Name, Mittel beim Treffer und Einstellung (Schwelle, Fenster), damit sich ein falscher Auslöser im
// Protokoll beurteilen lässt.
func wakeHitInfo(d *wakeword.Detector) string {
	c, w := d.Setting()
	return fmt.Sprintf("%s, p=%.2f, cutoff %.2f, window %d", d.Name, d.HitP, c, w)
}

// wakeStops: Das Aktivierungswort beendet einen klingelnden Timer, ohne zuzuhören (wie ESPHome-Sprachgeräte); eine
// Durchsage unterbricht es samt den wartenden, dann hört der Lautsprecher zu. true: nur gestoppt.
func (v *voiceSat) wakeStops() bool {
	if v.a.sch != nil && v.a.sch.DismissTimer() {
		logf("Voice assistant: wake word stopped the ringing timer")
		return true
	}
	if v.a.ann != nil && v.a.ann.Interrupt(3*time.Second) {
		logf("Voice assistant: wake word interrupted the announcement")
	}
	return false
}

// toneWake: kurzer aufsteigender Klang nach dem Aktivierungswort.
var toneWake = []note{{1047, 70}, {0, 15}, {1568, 110}, {0, 30}}

// wakeSound: what plays after the wake word: nothing, the owner's own tone (replaceTone keeps it short) or the built-in one.
func wakeSound(silent bool) []byte {
	if silent {
		return nil
	}
	if f := customTone(toneWake); f != "" {
		b, err := os.ReadFile(f)
		if d, perr := parseWAV(b); err == nil && perr == nil && d.pcmFormat == (pcmFormat{Rate: 48000, Channels: 2, Bits: 16}) && d.seconds() < 3 {
			return b[44:] // as replaceTone writes it, after a plain header; anything else (put there by hand) is left alone
		}
	}
	return toneBytes(toneWake)
}

func (v *voiceSat) chime() {
	pcm := wakeSound(v.a.st.Voice().WakeSilent)
	if pcm == nil {
		return
	}
	cmd := v.aplay(48000, 2, 2)
	in, err := cmd.StdinPipe()
	if err != nil || cmd.Start() != nil {
		return
	}
	in.Write(pcm)
	in.Close()
	cmd.Wait()
}

// checkWake: Plätze (Namen, höchstens 2, ohne doppelte), ausgeblendete (nur schlichte Namen) und das Feld älterer
// Versionen (immer ein eingebautes Wort).
func (v *VoiceSettings) checkWake() error {
	bad := uiErrorf("wake word: name of an installed model like hey_jarvis", "Aktivierungswort: Name eines installierten Modells wie hey_jarvis")
	var slots []string
	for _, w := range v.WakeWords {
		if w = strings.TrimSpace(w); !wakeName.MatchString(w) {
			return bad
		}
		if !slices.Contains(slots, w) && len(slots) < maxWakeWords {
			slots = append(slots, w)
		}
	}
	v.WakeWords = slots
	if v.WakeWord = strings.TrimSpace(v.WakeWord); v.WakeWord != "" && !wakeName.MatchString(v.WakeWord) {
		return bad
	}
	if i := slices.IndexFunc(slots, plainWakeName); i >= 0 {
		v.WakeWord = slots[i]
	} else if !plainWakeName(v.WakeWord) {
		v.WakeWord = ""
	}
	if len(v.HiddenWakeWords) > 16 {
		return bad
	}
	for _, h := range v.HiddenWakeWords {
		if !plainWakeName(h) {
			return bad
		}
	}
	return nil
}
