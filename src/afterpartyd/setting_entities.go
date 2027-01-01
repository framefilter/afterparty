package main

// Einstellungen als Entitäten in Home Assistant: mit Home Assistant ist die Weboberfläche aus. Klang, höchste Lautstärke,
// Absenkung bei Durchsagen, Quellen-Regel, Restzeit auf dem Ring, WLAN-Wächter und jeder Wecker (an/aus). Was hier fehlt,
// sind Listen, Dateien und Passwörter. Gespeichert wird wie von der Weboberfläche, mit denselben Prüfungen.

import (
	"math"
	"reflect"
	"slices"

	"afterparty/esphomeapi"
)

type switchSetting struct {
	id, name, icon string
	get            func(*Settings) bool
	set            func(*Settings, bool)
	there          func(*Settings) bool // nil: immer
}

var switchSettings = []switchSetting{
	{"loudness", "Loudness", "mdi:ear-hearing", func(s *Settings) bool { return s.Eq.Loudness },
		func(s *Settings, on bool) { s.Eq.Loudness = on }, nil},
	{"night_mode", "Night mode", "mdi:weather-night", func(s *Settings) bool { return s.Eq.Night },
		func(s *Settings, on bool) { s.Eq.Night = on }, nil},
	{"room_correction", "Room correction", "mdi:home-sound-in-outline", func(s *Settings) bool { return s.Eq.RoomOn },
		func(s *Settings, on bool) { s.Eq.RoomOn = on }, func(s *Settings) bool { return len(s.Eq.Room) > 0 }}, // ohne Filter wirkungslos
	{"wake_sound", "Wake sound", "mdi:ear-hearing", func(s *Settings) bool { return !s.Voice.WakeSilent },
		func(s *Settings, on bool) { s.Voice.WakeSilent = !on }, nil},
	{"timer_ring", "Timer on light ring", "mdi:timer-sand", func(s *Settings) bool { return s.Viz.TimerRing },
		func(s *Settings, on bool) { s.Viz.TimerRing = on }, func(*Settings) bool { return hw.has("ring") }},
	{"wifi_roaming", "Switch to better access point", "mdi:wifi-sync",
		func(s *Settings) bool { return s.Wifi.Enabled && !s.Wifi.Stay && !s.Wifi.DryRun }, setRoaming, nil},
}

type numberSetting struct {
	id, name, icon, unit string
	min, max             int
	get                  func(*Settings) int
	set                  func(*Settings, int)
}

var numberSettings = []numberSetting{
	{"bass", "Bass", "mdi:music-clef-bass", "dB", -eqMaxTone, eqMaxTone, func(s *Settings) int { return s.Eq.Bass },
		func(s *Settings, v int) { s.Eq.Bass = v }},
	{"treble", "Treble", "mdi:music-clef-treble", "dB", -eqMaxTone, eqMaxTone, func(s *Settings) int { return s.Eq.Treble },
		func(s *Settings, v int) { s.Eq.Treble = v }},
	// gespeichert heißt 0 "keine Grenze"; in Home Assistant ist das 100 %
	{"max_volume", "Highest volume", "mdi:volume-vibrate", "%", 1, 100, func(s *Settings) int {
		if s.Sources.Max == 0 {
			return 100
		}
		return s.Sources.Max
	}, func(s *Settings, v int) { s.Sources.Max = v % 100 }},
	{"listening_ducking", "Lower music while listening", "mdi:microphone-message", "dB", 0, 40,
		func(s *Settings) int { return s.Voice.DuckDB }, func(s *Settings, v int) { s.Voice.DuckDB = v }},
	{"announcement_ducking", "Lower music during announcements", "mdi:volume-minus", "dB", 0, 40,
		func(s *Settings) int { return s.Sources.DuckDB }, func(s *Settings, v int) { s.Sources.DuckDB = v }},
	{"announcement_volume", "Announcement volume (0 = same as music)", "mdi:bullhorn-variant-outline", "%", 0, 100,
		func(s *Settings) int { return s.Sources.AnnounceVol }, func(s *Settings, v int) { s.Sources.AnnounceVol = v }},
}

type selectSetting struct {
	id, name, icon string
	options        []selectOption // the first one also stands for an unknown stored value
	get            func(*Settings) string
	set            func(*Settings, string)
}

type selectOption struct{ value, name string }

var selectSettings = []selectSetting{
	{"second_source", "When a second source starts", "mdi:playlist-music", []selectOption{{"last", "Newest plays"}, {"mix", "All play together"}},
		func(s *Settings) string { return s.Sources.Policy }, func(s *Settings, v string) { s.Sources.Policy = v }},
	{"wake_sensitivity", "Wake word sensitivity", "mdi:tune-vertical", sensitivityOptions(),
		func(s *Settings) string { return s.Voice.WakeSens }, func(s *Settings, v string) { s.Voice.WakeSens = v }},
}

func sensitivityOptions() (out []selectOption) {
	for _, l := range wakeSensitivities {
		out = append(out, selectOption{l.id, l.name})
	}
	return out
}

func alarmEntityID(a Alarm) string { return "alarm_" + a.ID }

// setRoaming: aus heißt nur "nicht wechseln". Der Wächter läuft weiter: von ihm kommen Signal und Paketverlust, und er
// verbindet neu, wenn nichts mehr durchkommt.
func setRoaming(s *Settings, on bool) {
	s.Wifi.Enabled, s.Wifi.Stay = true, !on
	if on {
		s.Wifi.DryRun = false
	}
}

// alarmEntityNames: "Alarm 07:30" oder "Alarm 07:30 Work" ("Alarm" heißt auf der Weboberfläche jeder neue). Home Assistant
// erkennt eine Entität am Namen: gleiche Namen vertauschten dort die Wecker. Doppelte bekommen darum das Ende ihrer Kennung
// dazu, das beim Wecker bleibt (ein Platz in der Liste nicht).
func alarmEntityNames(alarms []Alarm) []string {
	names, count := make([]string, len(alarms)), map[string]int{}
	for i, a := range alarms {
		names[i] = "Alarm " + a.Time
		if a.Name != "" && a.Name != "Alarm" && a.Name != "Wecker" {
			names[i] += " " + a.Name
		}
		count[names[i]]++
	}
	for i, a := range alarms {
		if count[names[i]] > 1 {
			names[i] += " (" + a.ID[max(0, len(a.ID)-4):] + ")"
		}
	}
	return names
}

func (s *esphomeSvc) settingEntities() []espEntity {
	st := s.a.st.Snapshot() // einmal je Meldung: entities() entsteht jedes Mal neu
	var out []espEntity
	for _, d := range switchSettings {
		if d.there == nil || d.there(&st) {
			out = append(out, configSwitch(d.id, d.name, d.icon, func() bool { return d.get(&st) }))
		}
	}
	for _, d := range numberSettings {
		key := esphomeKey(d.id)
		out = append(out, espEntity{info: &esphomeapi.ListEntitiesNumberResponse{ObjectID: d.id, Key: key, Name: d.name, Icon: d.icon,
			MinValue: float32(d.min), MaxValue: float32(d.max), Step: 1, UnitOfMeasurement: d.unit, Mode: esphomeapi.NumberModeSlider,
			EntityCategory: esphomeapi.CategoryConfig}, state: func() esphomeapi.Message {
			return &esphomeapi.NumberStateResponse{Key: key, State: float32(d.get(&st))}
		}})
	}
	for _, d := range selectSettings {
		out = append(out, d.entity(&st))
	}
	for i, name := range alarmEntityNames(st.Alarms) {
		a := st.Alarms[i]
		out = append(out, configSwitch(alarmEntityID(a), name, "mdi:alarm", func() bool { return a.Enabled }))
	}
	return out
}

// settingCommand: Befehl für eine Einstellung? Dann speichern und allen melden.
func (s *esphomeSvc) settingCommand(m esphomeapi.Message) bool {
	st := s.a.st.Snapshot()
	var set func(*Settings)
	switch m := m.(type) {
	case *esphomeapi.SwitchCommandRequest:
		if set = switchChange(&st, m); set == nil {
			return s.alarmSwitch(&st, m)
		}
	case *esphomeapi.NumberCommandRequest:
		set = numberChange(m)
	case *esphomeapi.SelectCommandRequest:
		set = selectChange(m)
	}
	if set == nil {
		return false
	}
	s.saveSetting(set)
	return true
}

// saveSetting speichert und meldet nur, was sich ändert: eine Automation, die denselben Wert wiederholt, schriebe sonst
// jedes Mal auf den Flash.
func (s *esphomeSvc) saveSetting(set func(*Settings)) {
	before, after := s.a.st.Snapshot(), s.a.st.Snapshot()
	if set(&after); reflect.DeepEqual(before, after) {
		return
	}
	logSave("setting from Home Assistant", s.a.st.Update(set))
	s.a.emit("settings", nil)
}

func switchChange(st *Settings, m *esphomeapi.SwitchCommandRequest) func(*Settings) {
	for _, d := range switchSettings {
		if m.Key == esphomeKey(d.id) && (d.there == nil || d.there(st)) {
			return func(st *Settings) { d.set(st, m.State) }
		}
	}
	return nil
}

func numberChange(m *esphomeapi.NumberCommandRequest) func(*Settings) {
	for _, d := range numberSettings {
		if m.Key == esphomeKey(d.id) && !math.IsNaN(float64(m.State)) {
			v := int(math.Round(math.Max(float64(d.min), math.Min(float64(d.max), float64(m.State)))))
			return func(st *Settings) { d.set(st, v) }
		}
	}
	return nil
}

func (d selectSetting) entity(st *Settings) espEntity {
	key, names, cur := esphomeKey(d.id), []string{}, d.options[0].name
	for _, o := range d.options {
		names = append(names, o.name)
		if o.value == d.get(st) {
			cur = o.name
		}
	}
	return espEntity{info: &esphomeapi.ListEntitiesSelectResponse{ObjectID: d.id, Key: key, Name: d.name, Icon: d.icon,
		Options: names, EntityCategory: esphomeapi.CategoryConfig},
		state: func() esphomeapi.Message { return &esphomeapi.SelectStateResponse{Key: key, State: cur} }}
}

func selectChange(m *esphomeapi.SelectCommandRequest) func(*Settings) {
	for _, d := range selectSettings {
		for _, o := range d.options {
			if m.Key == esphomeKey(d.id) && m.State == o.name {
				return func(st *Settings) { d.set(st, o.value) }
			}
		}
	}
	return nil
}

// alarmSwitch: Schalter eines Weckers? Aus beendet ihn auch, wenn er gerade klingelt oder schlummert.
func (s *esphomeSvc) alarmSwitch(st *Settings, m *esphomeapi.SwitchCommandRequest) bool {
	i := slices.IndexFunc(st.Alarms, func(a Alarm) bool { return m.Key == esphomeKey(alarmEntityID(a)) })
	if i < 0 {
		return false
	}
	id := st.Alarms[i].ID
	s.saveSetting(func(st *Settings) {
		for i := range st.Alarms {
			if st.Alarms[i].ID == id {
				st.Alarms[i].Enabled = m.State
			}
		}
	})
	if !m.State {
		s.a.sch.dropParked(id)
		if s.a.sch.runningAlarm() == id {
			s.a.sch.StopAlarm()
		}
	}
	return true
}
