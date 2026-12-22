package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Eigene Modelle installieren, löschen, prüfen; eingebaute aus- und einblenden.

var wakeStoreMu sync.Mutex

// wakeID: Kennung aus einem Namen (Datei, Wortform): klein, nur a-z, 0-9 und _, höchstens 40 Zeichen.
func wakeID(s string) string {
	s = regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(s), "_")
	s = strings.Trim(s, "_")
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "_")
	}
	if s == "" {
		s = "model"
	}
	return s
}

func wakeSourceDir(source string) (prefix, dir string, ok bool) {
	for _, s := range wakeSources {
		if s.source == source {
			return s.prefix, filepath.Join(wakeCustomDir, s.dir), true
		}
	}
	return "", "", false
}

// wakeRoom: passt ein Modell von size Bytes (anstelle von replacing) in die Grenzen und auf /data?
func wakeRoom(replacing string, size int) error {
	if size > wakeMaxModel {
		return uiErrorf("model file larger than 512 KB", "Modelldatei größer als 512 KB")
	}
	n, total := 1, size
	for _, s := range wakeSources {
		files, _ := filepath.Glob(filepath.Join(wakeCustomDir, s.dir, "*"))
		for _, f := range files {
			base := strings.TrimSuffix(f, filepath.Ext(f))
			if base == replacing || strings.HasPrefix(filepath.Base(f), ".") {
				continue
			}
			if fi, err := os.Stat(f); err == nil && fi.Mode().IsRegular() {
				total += int(fi.Size())
				if strings.HasSuffix(f, ".tflite") {
					n++
				}
			}
		}
	}
	if n > wakeMaxModels {
		return uiErrorf("at most 8 own wake word models: delete one first", "höchstens 8 eigene Aktivierungswörter: erst eines löschen")
	}
	if total > wakeMaxTotal {
		return uiErrorf("own wake word models together at most 1 MB", "eigene Aktivierungswörter zusammen höchstens 1 MB")
	}
	return checkDataReserve(int64(size))
}

// installWake: Beschreibung und Modell prüfen (eigener Prozess) und erst danach an ihren Platz legen. Bis dahin liegen
// sie in einem eigenen Verzeichnis unter wake-custom (0600, nicht zu sehen); der Prüfvermerk kommt zuletzt, so ist
// ein halb installiertes Modell nie verwendbar. Ein Modell mit derselben Kennung wird ersetzt.
func (a *app) installWake(source, id string, manifest, model []byte) (wakeModel, error) {
	prefix, dir, ok := wakeSourceDir(source)
	if !ok || !wakeFileName.MatchString(id) {
		return wakeModel{}, uiErrorf("invalid wake word name", "ungültiger Name des Aktivierungsworts")
	}
	wakeStoreMu.Lock()
	defer wakeStoreMu.Unlock()
	final := filepath.Join(dir, id)
	if err := wakeRoom(final, len(model)+len(manifest)); err != nil {
		return wakeModel{}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return wakeModel{}, err
	}
	tmp, err := os.MkdirTemp(wakeCustomDir, ".tmp-")
	if err != nil {
		return wakeModel{}, err
	}
	defer os.RemoveAll(tmp)
	if err := writeNew(filepath.Join(tmp, id+".json"), manifest); err != nil {
		return wakeModel{}, err
	}
	if err := writeNew(filepath.Join(tmp, id+".tflite"), model); err != nil {
		return wakeModel{}, err
	}
	rec := runWakeCheck(tmp, id)
	if !rec.OK {
		return wakeModel{}, &uiError{en: rec.Error, de: rec.ErrorDe}
	}
	rec.Version = a.version
	b, _ := json.Marshal(rec)
	for _, ext := range []string{".ok", ".crashed", ".loading"} {
		os.Remove(final + ext)
	}
	for _, ext := range []string{".tflite", ".json"} {
		if err := os.Rename(filepath.Join(tmp, id+ext), final+ext); err != nil {
			return wakeModel{}, err
		}
	}
	if err := writePrivate(final+".ok", b); err != nil {
		return wakeModel{}, err
	}
	logf("Voice assistant: wake word %s%s installed (%q, %.1f ms per step)", prefix, id, rec.Phrase, rec.MsPerStep)
	a.wakeChanged()
	m := wakeModel{Name: prefix + id, Phrase: rec.Phrase, Source: source, Size: rec.Size, MsPerStep: rec.MsPerStep,
		SHA256: rec.SHA256, Cutoff: rec.Cutoff, Window: rec.Window, Languages: rec.Languages, dir: dir, file: id}
	m.Warning, m.WarningDe = wakeLoose(rec.Cutoff, rec.Window)
	return m, nil
}

func writeNew(p string, b []byte) error {
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// ownerModel: eigenes Modell zu einer Kennung (user_x, ha_x).
func ownerModel(name string) (wakeModel, bool) {
	for _, s := range wakeSources {
		if id, ok := strings.CutPrefix(name, s.prefix); ok && wakeFileName.MatchString(id) {
			dir := filepath.Join(wakeCustomDir, s.dir)
			if exists(filepath.Join(dir, id+".tflite")) {
				return wakeModel{Name: name, Source: s.source, dir: dir, file: id}, true
			}
		}
	}
	return wakeModel{}, false
}

// deleteWake: eigenes Modell löschen (eingebaute lassen sich nur ausblenden).
func (a *app) deleteWake(name string) error {
	m, ok := ownerModel(name)
	if !ok {
		return uiErrorf("no own wake word %s", "kein eigenes Aktivierungswort %s", name)
	}
	wakeStoreMu.Lock()
	for _, ext := range []string{".ok", ".tflite", ".json", ".crashed", ".loading"} {
		os.Remove(m.path(ext))
	}
	wakeStoreMu.Unlock()
	logf("Voice assistant: wake word %s deleted", name)
	a.wakeChanged()
	return nil
}

// recheckWake: eigenes Modell erneut prüfen (nach einem Update oder einem Absturz beim Laden).
func (a *app) recheckWake(name string) error {
	m, ok := ownerModel(name)
	if !ok {
		return uiErrorf("no own wake word %s", "kein eigenes Aktivierungswort %s", name)
	}
	wakeStoreMu.Lock()
	rec := runWakeCheck(m.dir, m.file)
	rec.Version = a.version
	b, _ := json.Marshal(rec)
	err := writePrivate(m.path(".ok"), b)
	if err == nil {
		os.Remove(m.path(".crashed"))
	}
	wakeStoreMu.Unlock()
	if !rec.OK {
		logf("Voice assistant: wake word %s failed its check: %s", name, rec.Error)
	}
	a.wakeChanged()
	return err
}

// readyGate: einmal geöffnet; wer wartet, wartet höchstens die Frist. Nie gestartet: offen.
type readyGate struct {
	mu sync.Mutex
	ch chan struct{}
}

func (g *readyGate) start() {
	g.mu.Lock()
	g.ch = make(chan struct{})
	g.mu.Unlock()
}

func (g *readyGate) open() {
	g.mu.Lock()
	if g.ch != nil {
		select {
		case <-g.ch:
		default:
			close(g.ch)
		}
	}
	g.mu.Unlock()
}

// wait: true, wenn offen (oder nie gestartet), false nach der Frist.
func (g *readyGate) wait(d time.Duration) bool {
	g.mu.Lock()
	ch := g.ch
	g.mu.Unlock()
	if ch == nil {
		return true
	}
	select {
	case <-ch:
		return true
	case <-time.After(d):
		return false
	}
}

// startWakeRecheck: Neuprüfung beim Start im Hintergrund; bis die Wörter der Plätze geprüft sind, wartet die
// Konfiguration für Home Assistant (esphome_wake.go), sonst fehlten sie dort und seine Auswahl fiele auf "No wake word".
func (a *app) startWakeRecheck() {
	a.wakeChecked.start()
	go func() {
		a.recheckWakeAfterUpdate()
		a.wakeChecked.open()
	}()
}

// recheckWakeAfterUpdate: beim Start eigene Modelle ohne Prüfvermerk (nach dem Wiederherstellen) oder mit einem von
// einer anderen Version (der Interpreter kann sich geändert haben) neu prüfen. Beiseitegelegte bleiben, bis der
// Besitzer sie prüfen lässt; abgelehnte derselben Version auch.
func (a *app) recheckWakeAfterUpdate() {
	slots := wakeSlots(a.st.Voice())
	other := func(m wakeModel) int {
		if slices.Contains(slots, m.Name) {
			return 0
		}
		return 1
	}
	models := wakeCatalog(nil, a.version)
	slices.SortStableFunc(models, func(x, y wakeModel) int { return other(x) - other(y) }) // die der Plätze zuerst
	for _, m := range models {
		if other(m) == 1 {
			a.wakeChecked.open()
		}
		if m.Source == "builtin" || exists(m.path(".crashed")) {
			continue
		}
		var rec wakeCheck
		b, err := os.ReadFile(m.path(".ok"))
		if err != nil || json.Unmarshal(b, &rec) != nil || rec.Version != a.version {
			logErr("wake word check", a.recheckWake(m.Name))
		}
	}
}

// setWakeHidden: eingebautes Modell aus- oder einblenden.
func (a *app) setWakeHidden(name string, hidden bool) error {
	if !slices.ContainsFunc(builtinWakeModels(nil), func(m wakeModel) bool { return m.Name == name }) {
		return uiErrorf("only built-in wake words can be hidden", "nur eingebaute Aktivierungswörter lassen sich ausblenden")
	}
	err := a.st.Update(func(s *Settings) {
		h := slices.DeleteFunc(slices.Clone(s.Voice.HiddenWakeWords), func(x string) bool { return x == name })
		if hidden {
			h = append(h, name)
		}
		s.Voice.HiddenWakeWords = h
	})
	a.wakeChanged()
	return err
}

// wakeChanged: Katalog neu lesen, Aufnahme neu starten, Oberfläche und Home Assistant benachrichtigen.
func (a *app) wakeChanged() {
	wakeGen.Add(1)
	a.emit("settings", nil)
	if a.voice != nil {
		a.voice.wake()
	}
	if a.esphome != nil {
		a.esphome.wakeNamesChanged()
	}
}

// setWakeSlots: Plätze setzen (leer: keines); das Feld älterer Versionen folgt (checkWake).
func (a *app) setWakeSlots(ids []string) {
	logSave("wake word", a.st.Update(func(st *Settings) {
		v := &st.Voice
		v.WakeWords, v.WakeOff = slices.Clone(ids), len(ids) == 0
		v.checkWake()
	}))
	a.emit("settings", nil)
	if a.voice != nil {
		a.voice.wake()
	}
}
