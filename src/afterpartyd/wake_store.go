package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// Modelle für das Aktivierungswort. Eingebaute (share/wake, vom Paket, Kennung = Dateiname) kommen und gehen mit
// Updates; der Besitzer kann sie nur ausblenden (voice.hiddenWakeWords), ein gelöschtes käme mit dem nächsten Update
// wieder. Eigene liegen in wake-custom/ (kein Update-Pfad): hochgeladen oder per Link (user/, Kennung user_<id>) und
// aus Home Assistant (ha/, Kennung ha_<id>). Ein eigenes Modell gilt nur mit Prüfvermerk <id>.ok aus der Prüfung im
// eigenen Prozess (wake_check.go), passend zu Größe und Version des Dienstes; Prüfsumme beim Laden.
var wakeCustomDir = filepath.Join(dataDir, "wake-custom")

type wakeModel struct {
	Name      string   `json:"name"`
	Phrase    string   `json:"phrase"`
	Languages []string `json:"languages"`
	Author    string   `json:"author,omitempty"`
	Website   string   `json:"website,omitempty"`
	Source    string   `json:"source"` // builtin | user | ha
	Hidden    bool     `json:"hidden,omitempty"`
	Size      int      `json:"size,omitempty"`
	MsPerStep float64  `json:"msPerStep,omitempty"`
	SHA256    string   `json:"sha256,omitempty"`
	Error     string   `json:"error,omitempty"`
	ErrorDe   string   `json:"errorDe,omitempty"`
	Warning   string   `json:"warning,omitempty"` // Schwelle/Fenster lockerer als die Untergrenze (wakeLoose)
	WarningDe string   `json:"warningDe,omitempty"`
	Cutoff    float64  `json:"cutoff"`
	Window    int      `json:"window"`
	dir, file string
}

func (m wakeModel) usable() bool { return !m.Hidden && m.Error == "" }
func (m wakeModel) path(ext string) string {
	return filepath.Join(m.dir, m.file+ext)
}

// Kennungen: eingebaute schlicht, eigene mit Vorsilbe (ein eigenes Modell kann nie ein eingebautes vertreten).
var (
	wakeName     = regexp.MustCompile(`^(user_|ha_)?[a-z0-9_]{1,40}$`)
	wakeFileName = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)
)

const defaultWakeWord = "hey_jarvis"

// plainWakeName: Name eines eingebauten Modells (ohne die Vorsilben der eigenen).
func plainWakeName(n string) bool {
	return wakeFileName.MatchString(n) && !strings.HasPrefix(n, "user_") && !strings.HasPrefix(n, "ha_")
}

// Grenzen des Speichers für eigene Modelle (Platz auf /data für Updates).
const (
	wakeMaxModels = 8
	wakeMaxModel  = 512 << 10
	wakeMaxTotal  = 1 << 20
)

var wakeSources = []struct{ source, prefix, dir string }{{"user", "user_", "user"}, {"ha", "ha_", "ha"}}

// wakeGen: Stand des Speichers (Installieren, Löschen, Prüfen); der Katalog wird je Stand einmal gelesen.
var (
	wakeGen   atomic.Int64
	wakeCache struct {
		sync.Mutex
		key    string
		models []wakeModel
	}
)

// wakeCatalog: alle Modelle, auch ausgeblendete und fehlerhafte (für die Weboberfläche). version: des Dienstes.
func wakeCatalog(hidden []string, version string) []wakeModel {
	key := strings.Join([]string{wakeDir, wakeCustomDir, version, strings.Join(hidden, ","), strconv.FormatInt(wakeGen.Load(), 10)}, "|")
	wakeCache.Lock()
	defer wakeCache.Unlock()
	if wakeCache.key == key {
		return slices.Clone(wakeCache.models)
	}
	out := builtinWakeModels(hidden)
	for _, s := range wakeSources {
		out = append(out, ownerWakeModels(s.source, s.prefix, filepath.Join(wakeCustomDir, s.dir), version)...)
	}
	wakeCache.key, wakeCache.models = key, out
	return slices.Clone(out)
}

// wakeModels: verwendbare Modelle (nicht ausgeblendet, ohne Fehler): eingebaute (Standardwort zuerst), dann eigene.
func wakeModels(hidden []string, version string) []wakeModel {
	var out []wakeModel
	for _, m := range wakeCatalog(hidden, version) {
		if m.usable() {
			out = append(out, m)
		}
	}
	return out
}

func builtinWakeModels(hidden []string) []wakeModel {
	files, _ := filepath.Glob(filepath.Join(wakeDir, "*.json"))
	var out []wakeModel
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		if !plainWakeName(name) {
			continue
		}
		if _, err := os.Stat(filepath.Join(wakeDir, name+".tflite")); err != nil {
			continue
		}
		b, err := os.ReadFile(f)
		var j wakeManifest
		if err != nil || json.Unmarshal(b, &j) != nil || j.WakeWord == "" {
			continue
		}
		out = append(out, wakeModel{Name: name, Phrase: j.WakeWord, Languages: j.Langs, Author: j.Author, Website: j.Website,
			Source: "builtin", Hidden: slices.Contains(hidden, name), Cutoff: j.Micro.Cutoff, Window: j.Micro.Window,
			dir: wakeDir, file: name})
	}
	slices.SortFunc(out, func(a, b wakeModel) int {
		if (a.Name == defaultWakeWord) != (b.Name == defaultWakeWord) {
			if a.Name == defaultWakeWord {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// ownerWakeModels: eigene Modelle eines Verzeichnisses, Angaben aus dem Prüfvermerk (geprüft, nicht aus der Datei).
func ownerWakeModels(source, prefix, dir, version string) []wakeModel {
	files, _ := filepath.Glob(filepath.Join(dir, "*.tflite"))
	var out []wakeModel
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), ".tflite")
		if !wakeFileName.MatchString(id) {
			continue
		}
		m := wakeModel{Name: prefix + id, Phrase: id, Source: source, dir: dir, file: id}
		fi, _ := os.Stat(f)
		var rec wakeCheck
		b, err := os.ReadFile(m.path(".ok"))
		switch {
		case exists(m.path(".crashed")):
			m.Error, m.ErrorDe = "the speaker stopped while loading this model; check it again or delete it",
				"der Lautsprecher ist beim Laden dieses Modells ausgefallen; erneut prüfen oder löschen"
		case err != nil || json.Unmarshal(b, &rec) != nil || !rec.OK:
			m.Error, m.ErrorDe = "not checked yet", "noch nicht geprüft"
			if rec.Error != "" {
				m.Error, m.ErrorDe = rec.Error, rec.ErrorDe
			}
		case fi == nil || int(fi.Size()) != rec.Size:
			m.Error, m.ErrorDe = "model file changed since the check", "Modelldatei seit der Prüfung geändert"
		case rec.Version != version:
			m.Error, m.ErrorDe = "check pending after an update", "Prüfung nach einem Update steht aus"
		}
		if rec.Phrase != "" {
			m.Phrase = rec.Phrase
		}
		m.Languages, m.Size, m.MsPerStep, m.SHA256, m.Cutoff, m.Window = rec.Languages, rec.Size, rec.MsPerStep, rec.SHA256, rec.Cutoff, rec.Window
		m.Warning, m.WarningDe = wakeLoose(rec.Cutoff, rec.Window)
		out = append(out, m)
	}
	return out
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// wakeOffered: verwendbare Modelle mit eindeutiger Wortform, wie linux-voice-assistant: Home Assistant ordnet die
// Auswahl nach der Wortform und wählt danach den Assistenten. Bei gleicher Wortform (ohne Groß/klein) gilt hochgeladen
// vor Home Assistant vor eingebaut; das verdeckte wird nicht angeboten.
func wakeOffered(models []wakeModel) []wakeModel {
	rank := map[string]int{"builtin": 0, "ha": 1, "user": 2}
	win := map[string]int{}
	var out []wakeModel
	for _, m := range models {
		k := strings.ToLower(strings.TrimSpace(m.Phrase))
		if i, ok := win[k]; !ok {
			win[k] = len(out)
			out = append(out, m)
		} else if rank[m.Source] > rank[out[i].Source] {
			out[i] = m
		}
	}
	return out
}

// samePhraseWinner: das angebotene Modell mit derselben Wortform wie name (ein verdecktes vertritt so sein Gewinner).
func samePhraseWinner(models, offered []wakeModel, name string) string {
	i := slices.IndexFunc(models, func(m wakeModel) bool { return m.Name == name })
	if i < 0 {
		return ""
	}
	k := strings.ToLower(strings.TrimSpace(models[i].Phrase))
	for _, o := range offered {
		if strings.ToLower(strings.TrimSpace(o.Phrase)) == k {
			return o.Name
		}
	}
	return ""
}

// readWakeModel: Modelldatei eines Eintrags; bei eigenen muss die Prüfsumme zum Prüfvermerk passen.
func readWakeModel(m wakeModel) ([]byte, error) {
	b, err := os.ReadFile(m.path(".tflite"))
	if err != nil || m.Source == "builtin" {
		return b, err
	}
	if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != m.SHA256 {
		return nil, uiErrorf("model file of %s changed since its check", "Modelldatei von %s seit der Prüfung geändert", m.Name)
	}
	return b, nil
}

// loadingGuard: Absturzschutz beim Laden eines eigenen Modells. Der Merker <id>.loading steht, solange geladen wird;
// findet ihn der nächste Start (sweepWakeCrashes), war das Modell wohl schuld und bleibt beiseite (<id>.crashed),
// bis der Besitzer es neu prüft oder löscht. So bringt ein Modell den Lautsprecher nicht in die Neustart-Bremse.
func loadingGuard(m wakeModel) func() {
	if m.Source == "builtin" {
		return func() {}
	}
	os.WriteFile(m.path(".loading"), nil, 0o600)
	return func() { os.Remove(m.path(".loading")) }
}

// sweepWakeCrashes: beim Start, bevor ein Modell geladen wird.
func sweepWakeCrashes() {
	for _, s := range wakeSources {
		marks, _ := filepath.Glob(filepath.Join(wakeCustomDir, s.dir, "*.loading"))
		for _, mk := range marks {
			base := strings.TrimSuffix(mk, ".loading")
			os.Rename(mk, base+".crashed")
			os.Remove(base + ".ok")
			logf("Voice assistant: wake word %s%s set aside: the speaker stopped while loading it", s.prefix, filepath.Base(base))
		}
	}
	wakeGen.Add(1)
}
