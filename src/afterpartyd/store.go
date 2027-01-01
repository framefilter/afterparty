package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Einstellungen von afterpartyd (Weboberfläche, Home Assistant, Wecker, Tasten ...), als JSON auf /data.
// Gemeinsame Schlüssel der Dienst-Skripte (Gerätename, Sendspin-Server, Bluetooth-Modus ...) stehen in der
// Shell-Konfiguration, siehe cfg.go.

type Preset struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	UUID string `json:"uuid,omitempty"` // aus der Sendersuche (radio-browser.info)
}

type Alarm struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Time     string `json:"time"` // "07:30"
	Days     []int  `json:"days"` // 0 = Sonntag ... 6 = Samstag; leer = täglich
	Enabled  bool   `json:"enabled"`
	Source   string `json:"source"` // "tone", "radio:<Index>" oder "url:<Adresse>" (Stream oder Datei, z. B. vom Musikserver)
	Volume   int    `json:"volume"` // Ziel-Lautstärke in %, 0 = unverändert
	RampSecs int    `json:"rampSecs"`
	Snooze   int    `json:"snoozeMin"`
	MaxMins  int    `json:"maxMins"` // automatisch stoppen
	// Lichtwecker: so viele Minuten vor der Weckzeit wird der Leuchtring langsam heller (rot -> warmweiß), 0 = aus
	Sunrise int `json:"sunriseMin"`
	// Beim Stoppen über so viele Sekunden leiser werden, statt abrupt zu enden
	FadeOut int `json:"fadeOutSecs"`
	// Einmal aussetzen: an diesem Tag (JJJJ-MM-TT, Zeitzone des Weckers) nicht klingeln
	SkipDate string `json:"skipDate"`
}

type Timer struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	End   time.Time `json:"end"`
	Total int       `json:"total"`           // Sekunden
	Voice string    `json:"voice,omitempty"` // per Sprache gestellt: Kennung des Timers in Home Assistant
}

type WifiSettings struct {
	Enabled     bool `json:"enabled"`
	IntervalSec int  `json:"intervalSec"`
	LossPct     int  `json:"lossPct"`     // ab diesem Paketverlust gilt die Verbindung als schlecht
	RttMs       int  `json:"rttMs"`       // ab dieser mittleren Laufzeit
	Prefer5GHz  bool `json:"prefer5GHz"`  // 5-GHz-Kandidaten zuerst
	PenaltyMins int  `json:"penaltyMins"` // so lange meidet er einen als schlecht erkannten Access Point
	DryRun      bool `json:"dryRun"`      // nur protokollieren, nicht wechseln
	Stay        bool `json:"stay"`        // nicht wechseln, aber weiter messen und bei toter Verbindung neu verbinden
}

type Settings struct {
	Schema int `json:"schema"` // Stand der Datei (settingsSchema), für Umzüge beim Laden
	// Umzug auf settingsSchema 2 von einem Lautsprecher mit ESPHome: dessen API-Schlüssel sind zu entfernen. Steht in
	// der Datei, bis migrateAPIKeys das Entfernen gespeichert hat; bis dahin gilt kein Schlüssel.
	APIKeysPurge bool                         `json:"apiKeysPurge,omitempty"`
	SetupDone    bool                         `json:"setupDone"` // Einrichtungsassistent der Oberfläche durchlaufen
	Timezone     string                       `json:"timezone"`
	Radio        []Preset                     `json:"radio"`
	Alarms       []Alarm                      `json:"alarms"`
	Timers       []Timer                      `json:"timers"`
	Buttons      map[string]map[string]string `json:"buttons"` // Taste -> Druckart -> Aktion
	Wifi         WifiSettings                 `json:"wifi"`
	Viz          VizSettings                  `json:"viz"`      // Leuchtring als Visualizer (viz.go)
	Sources      SourceSettings               `json:"sources"`  // Quellen-Regel und Lautstärkegrenzen (sources.go)
	Eq           EqSettings                   `json:"eq"`       // Klang (eq.go)
	Update       UpdateSettings               `json:"update"`   // Updates aus der Oberfläche (update.go)
	Syslog       SyslogSettings               `json:"syslog"`   // Protokolle an einen Syslog-Server (logs.go)
	Briefing     BriefingSettings             `json:"briefing"` // Morgen-Briefing (briefing.go)
	HA           HASettings                   `json:"homeAssistant"`
	Voice        VoiceSettings                `json:"voice"`  // Sprachassistent (voice.go)
	Peers        []Peer                       `json:"peers"`  // andere Afterparty (peers.go)
	Output       OutputSettings               `json:"output"` // Ausgabe der Tonkette (output.go); gerätebezogen, wird nicht zwischen Geräten kopiert
}

func defaultSettings() Settings {
	return Settings{
		Timezone: defaultTimezone,
		// Sender für Hörer überall (hörerfinanzierte Internetsender), keine eines einzelnen Landes
		Radio: []Preset{
			{Name: "SomaFM Groove Salad", URL: "http://ice1.somafm.com/groovesalad-128-mp3"},
			{Name: "Radio Paradise", URL: "http://stream.radioparadise.com/mp3-128"},
		},
		Buttons: map[string]map[string]string{
			"mic": {"short": "smart"},
		},
		Wifi:     WifiSettings{Enabled: true, IntervalSec: 20, LossPct: 20, RttMs: 150, Prefer5GHz: false, PenaltyMins: 30},
		Viz:      VizSettings{Mode: "off", Color: "rainbow", Brightness: 60, TimerRing: true},
		Sources:  SourceSettings{Policy: "last", Limits: map[string]SourceLimit{}, DuckDB: 15},
		Eq:       defaultEq(),
		Briefing: defaultBriefing(),
		Voice:    defaultVoice(),
		HA:       HASettings{Link: "esphome"},
		Schema:   settingsSchema,
	}
}

// settingsSchema: Stand der Einstellungsdatei. 4: music 40 dB down while listening, before 20. 3: button names (migrateButtons). 2: nur noch ESPHome als Anbindung (ohne Feld: ältere Versionen).
const settingsSchema = 4

// defaultTimezone: Zeitzone einer neuen Installation, bis der Installer (TIMEZONE) oder die Oberfläche eine setzt
const defaultTimezone = "UTC"

// adoptConfigTimezone: die Zeitzone der Konfiguration (TIMEZONE, vom Installer) gilt, solange die Einstellung leer ist
// oder die Vorgabe trägt.
func adoptConfigTimezone(st *store, tz string) {
	if tz != "" && (st.S.Timezone == "" || st.S.Timezone == defaultTimezone) {
		logSave("time zone", st.Update(func(s *Settings) { s.Timezone = tz }))
	}
}

type store struct {
	mu       sync.Mutex
	path     string
	S        Settings
	now      func() time.Time
	prevSave time.Time // letzte Kopie nach <path>.prev
}

// prevEvery: so oft höchstens wird die letzte gute Kopie (<path>.prev) beim Speichern nachgezogen
const prevEvery = 10 * time.Minute

// loadStore liest die Einstellungen. Eine Datei, die sich nicht lesen lässt, wird nie still durch Vorgaben ersetzt
// (das kostete alle Wecker): sie bleibt als <path>.bad erhalten, die letzte gute Kopie <path>.prev springt ein, und
// beides steht im Protokoll. Ein einzelnes Feld mit falschem Typ (etwa nach einem Rückfall auf eine ältere Version)
// kostet nur dieses Feld.
// adoptLegacySettings: bis zur Umbenennung (Dezember 2026) hießen die Einstellungen leuchtfeuerd.json. migrate.sh
// benennt sie um, sobald leuchtfeuerd beendet ist; lief es dabei noch, übernimmt afterpartyd sie hier (eine Version
// lang), statt mit Vorgaben zu beginnen. Vorhandene neue bleiben unberührt.
func adoptLegacySettings(path string) {
	if filepath.Base(path) != "afterpartyd.json" {
		return
	}
	legacy := filepath.Join(filepath.Dir(path), "leuchtfeuerd.json")
	for _, sfx := range []string{"", ".prev"} {
		if _, err := os.Lstat(path + sfx); os.IsNotExist(err) {
			if err := os.Rename(legacy+sfx, path+sfx); err == nil {
				logf("settings: %s taken over as %s", filepath.Base(legacy+sfx), filepath.Base(path+sfx))
			}
		}
	}
}

func loadStore(path string) *store {
	st := &store{path: path, S: defaultSettings(), now: time.Now}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return st
	}
	if err == nil {
		if s, ok := decodeSettings(b, path); ok {
			st.S = s
			st.copyPrev(b)
			return st
		}
	} else {
		logf("Settings %s unreadable: %v", path, err)
	}
	if err := os.Rename(path, path+".bad"); err == nil {
		logf("Settings: unreadable file kept as %s.bad", path)
	}
	if pb, err := os.ReadFile(path + ".prev"); err == nil {
		if s, ok := decodeSettings(pb, path+".prev"); ok {
			logf("Settings: using the last good copy %s.prev", path)
			st.S = s
			return st
		}
	}
	logf("ERROR: Settings: no good copy, starting with defaults (alarms and links are empty)")
	return st
}

// decodeSettings: false bei kaputtem JSON; falsche Feldtypen nur protokolliert
func decodeSettings(b []byte, name string) (Settings, bool) {
	var s Settings
	err := json.Unmarshal(b, &s)
	var te *json.UnmarshalTypeError
	switch {
	case errors.As(err, &te):
		logf("Settings %s: field %s has the wrong type (%v), its default is used", name, te.Field, te.Value)
	case err != nil:
		logf("Settings %s unreadable: %v", name, err)
		return s, false
	}
	if !bytes.Contains(b, []byte(`"setupDone"`)) {
		s.SetupDone = true // vorhandene Installation: schon eingerichtet, kein Assistent
	}
	return mergeDefaults(s), true
}

// copyPrev: letzte gute Kopie schreiben
func (st *store) copyPrev(b []byte) {
	if err := writePrivate(st.path+".prev", b); err != nil {
		logf("Settings: copy %s.prev: %v", st.path, err)
		return
	}
	st.prevSave = st.now()
}

// moveSchema: what changed its meaning since the file was written (settingsSchema).
func (s *Settings) moveSchema() {
	if s.Schema < 2 && s.HA.Link == "esphome" {
		s.APIKeysPurge = true // migrateAPIKeys
	}
	if s.Schema < 3 {
		s.Buttons = migrateButtons(s.Buttons)
	}
	if s.Schema < 4 && s.Voice.DuckDB == 20 { // the old default; any other value is the owner's
		s.Voice.DuckDB = defaultVoice().DuckDB
	}
}

// mergeDefaults füllt Lücken einer älteren Datei mit Standardwerten.
func mergeDefaults(s Settings) Settings {
	d := defaultSettings()
	if s.Timezone == "" {
		s.Timezone = d.Timezone
	}
	if s.Radio == nil {
		s.Radio = d.Radio
	}
	if s.Buttons == nil {
		s.Buttons = d.Buttons
	}
	if s.Wifi.IntervalSec == 0 {
		s.Wifi = d.Wifi
	}
	if s.Viz.Mode == "" {
		s.Viz = d.Viz
	}
	if s.Sources.Policy == "" {
		s.Sources.Policy = d.Sources.Policy
		s.Sources.DuckDB = d.Sources.DuckDB
	}
	if s.Sources.Limits == nil {
		s.Sources.Limits = map[string]SourceLimit{}
	}
	if s.Eq.Version == 0 {
		s.Eq = d.Eq
	}
	if s.Briefing.Items == nil {
		s.Briefing = d.Briefing
	}
	s.Briefing.Items = dropRemovedBriefItems(s.Briefing.Items)
	if s.Voice.Mode == "" { // ohne Bereich (jede gespeicherte Fassung hat einen Modus)
		off := s.Voice.Muted // the only thing a restored backup without the section says (withMicOff)
		s.Voice = d.Voice
		s.Voice.Muted = off
	}
	if s.Voice.Mode != "button" {
		s.Voice.Mode = "local" // "wake" (Wort in Home Assistant) ging nur über Wyoming
	}
	s.moveSchema()
	s.HA.Link = "esphome" // die einzige Anbindung; auch "legacy" und leer älterer Versionen
	s.Schema = settingsSchema
	return s
}

// Update wendet f unter Sperre an und speichert danach atomar.
func (st *store) Update(f func(s *Settings)) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	f(&st.S)
	b, err := json.MarshalIndent(st.S, "", "  ")
	if err != nil {
		return err
	}
	if err := writePrivate(st.path, b); err != nil {
		return err
	}
	if st.prevSave.IsZero() || st.now().Sub(st.prevSave) >= prevEvery {
		st.copyPrev(b)
	}
	return nil
}

// logSave protokolliert einen Fehler beim Speichern, den der Aufrufer nicht weitergeben kann.
func logSave(what string, err error) {
	if err != nil {
		logf("Saving %s: %v", what, err)
	}
}

// Viz liefert die Visualizer-Einstellungen ohne JSON-Rundlauf (wird 25-mal je Sekunde gelesen).
// RGB ist ein Array (kein Slice): die Kopie teilt nichts.
func (st *store) Viz() VizSettings {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.S.Viz
}

// Voice: Einstellungen des Sprachassistenten (nur Werte, die Kopie ist vollständig; für häufige Abfragen).
func (st *store) Voice() VoiceSettings {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.S.Voice
}

// VizTimers: Ring-Einstellungen und Timer (für die Timer-Anzeige des Rings, 25-mal je Sekunde).
func (st *store) VizTimers() (VizSettings, []Timer) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.S.Timers) == 0 {
		return st.S.Viz, nil
	}
	return st.S.Viz, append([]Timer(nil), st.S.Timers...)
}

// Redacted liefert eine Kopie ohne Geheimnisse (für die Oberfläche und das Diagnosepaket).
// Leere Geheimnisse bedeuten beim Speichern "unverändert".
func (st *store) Redacted() Settings {
	s := st.Snapshot()
	s.HA.TokenSet, s.HA.Token = s.HA.Token != "", ""
	for i := range s.Peers {
		s.Peers[i].Token = ""
	}
	return s
}

// Snapshot liefert eine Kopie (JSON-Rundlauf, damit Slices/Maps nicht geteilt werden).
func (st *store) Snapshot() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	b, _ := json.Marshal(st.S)
	var s Settings
	json.Unmarshal(b, &s)
	return s
}

// syslog: nur diese Einstellung, ohne alles zu kopieren (wird je Protokollzeile gefragt).
func (st *store) syslog() SyslogSettings {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.S.Syslog
}

// checkRadio schneidet Leerraum ab; jeder Sender braucht Name und http(s)-Adresse.
func checkRadio(list *[]Preset) error {
	v := *list
	for i := range v {
		v[i].Name, v[i].URL = strings.TrimSpace(v[i].Name), strings.TrimSpace(v[i].URL)
		if v[i].Name == "" || !isMediaURL(v[i].URL) {
			return uiErrorf("station %d: name and http(s) address required", "Sender %d: Name und http(s)-Adresse nötig", i+1)
		}
	}
	return nil
}

// migrateButtons: until schema 3 the mic button had a name the speaker never sends, so its default did nothing; and that
// default would have muted the sound, not the microphone.
func migrateButtons(b map[string]map[string]string) map[string]map[string]string {
	if m := b["mic"]; m["short"] == "mute_toggle" {
		m["short"] = "smart"
	}
	return buttonNames(b, true)
}

// buttonNames: mappings under the speaker's own names and values ("micmute"/"0", as learned before schema 3 or copied from
// such a speaker) under ours. Two for the same press: learned = the speaker's name wins (it was the one that worked).
func buttonNames(b map[string]map[string]string, learned bool) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, ours := range []bool{learned, !learned} { // the later one wins
		for _, name := range slices.Sorted(maps.Keys(b)) {
			for _, press := range slices.Backward(slices.Sorted(maps.Keys(b[name]))) { // "0" over "1"
				n, p := pressed(name, press)
				if ours != (n == name && p == press) {
					continue
				}
				if out[n] == nil {
					out[n] = map[string]string{}
				}
				out[n][p] = b[name][press]
			}
		}
	}
	return out
}

// checkButtons lässt nur bekannte Aktionen zu.
func checkButtons(m *map[string]map[string]string) error {
	known := map[string]bool{}
	for _, n := range actionNames {
		known[n] = true
	}
	for b, presses := range *m {
		for p, act := range presses {
			if !known[act] {
				return uiErrorf("button %s/%s: unknown action %q", "Taste %s/%s: unbekannte Aktion %q", b, p, act)
			}
		}
	}
	*m = buttonNames(*m, false)
	return nil
}

// check hält die Schwellen in sinnvollen Grenzen.
func (v *WifiSettings) check() error {
	v.IntervalSec = clamp(v.IntervalSec, 10, 600)
	v.LossPct = clamp(v.LossPct, 1, 100)
	v.RttMs = clamp(v.RttMs, 20, 5000)
	v.PenaltyMins = clamp(v.PenaltyMins, 1, 1440)
	return nil
}

type timezoneReq struct {
	Timezone string `json:"timezone"`
}

func (v *timezoneReq) check() error {
	if _, err := time.LoadLocation(v.Timezone); err != nil {
		return uiErrorf("unknown time zone %q", "Zeitzone %q unbekannt", v.Timezone)
	}
	return nil
}
