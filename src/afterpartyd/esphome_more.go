package main

import (
	"slices"
	"time"

	"afterparty/esphomeapi"
)

// Entitäten, die früher nur die MQTT-Anbindung bot: "Läuft gerade" (Titel, Interpret), Timer starten und zählen,
// Zustand des Weckers, WLAN-Verlust, Start des Geräts, Klingel und Piepton (espButtons) und die Tasten des Geräts als
// Ereignisse.

// espEventValues: Druckarten, die Home Assistant als Ereignis bekommt (andere Werte gehen nicht hinaus).
var espEventValues = []string{"short", "double", "triple", "long"}

// espEventButtons: Tasten mit Ereignis. Das Drehrad (volumeup/volumedown) ist die Lautstärke des Mediaplayers; ein
// Ereignis bei jeder Raste füllte nur die Datenbank von Home Assistant.
func espEventButtons() []string {
	var out []string
	for _, b := range hw.ButtonNames {
		if b != "volumeup" && b != "volumedown" {
			out = append(out, b)
		}
	}
	return out
}

func (s *esphomeSvc) moreEntities() []espEntity {
	text := func(id, name, icon, class string, cat uint32, val func() (string, bool)) espEntity {
		return espEntity{info: &esphomeapi.ListEntitiesTextSensorResponse{ObjectID: id, Key: esphomeKey(id), Name: name,
			Icon: icon, DeviceClass: class, EntityCategory: cat}, state: func() esphomeapi.Message {
			v, ok := val()
			return &esphomeapi.TextSensorStateResponse{Key: esphomeKey(id), State: v, MissingState: !ok}
		}}
	}
	title := func() (string, bool) { t, _ := s.nowPlaying(); return t, true }
	artist := func() (string, bool) { _, a := s.nowPlaying(); return a, true }
	out := []espEntity{
		text("media_title", "Title", "mdi:music-note", "", 0, title),
		text("media_artist", "Artist", "mdi:account-music", "", 0, artist),
		text("alarm_state", "Alarm state", "mdi:alarm-light", "", 0, func() (string, bool) { return s.a.sch.State().State, true }),
		text("last_boot", "Last boot", "", "timestamp", esphomeapi.CategoryDiagnostic, s.lastBoot),
		{info: &esphomeapi.ListEntitiesSensorResponse{ObjectID: "running_timers", Key: esphomeKey("running_timers"),
			Name: "Running timers", Icon: "mdi:timer-sand", StateClass: esphomeapi.StateClassMeasurement},
			state: func() esphomeapi.Message {
				return &esphomeapi.SensorStateResponse{Key: esphomeKey("running_timers"), State: float32(len(s.a.st.Snapshot().Timers))}
			}},
		{info: &esphomeapi.ListEntitiesSensorResponse{ObjectID: "wifi_loss", Key: esphomeKey("wifi_loss"), Name: "Wi-Fi packet loss",
			Icon: "mdi:wifi-alert", UnitOfMeasurement: "%", StateClass: esphomeapi.StateClassMeasurement,
			EntityCategory: esphomeapi.CategoryDiagnostic}, state: func() esphomeapi.Message {
			w := orZero(s.a.wifiFn)
			return &esphomeapi.SensorStateResponse{Key: esphomeKey("wifi_loss"), State: float32(w.LossPct), MissingState: w.RSSI == 0}
		}},
		{info: &esphomeapi.ListEntitiesNumberResponse{ObjectID: "start_timer", Key: esphomeKey("start_timer"), Name: "Start timer",
			Icon: "mdi:timer-outline", MinValue: 1, MaxValue: 600, Step: 1, UnitOfMeasurement: "min", Mode: esphomeapi.NumberModeBox},
			state: func() esphomeapi.Message {
				return &esphomeapi.NumberStateResponse{Key: esphomeKey("start_timer"), MissingState: true}
			}},
	}
	for _, b := range espEventButtons() {
		id := "button_" + b
		out = append(out, espEntity{info: &esphomeapi.ListEntitiesEventResponse{ObjectID: id, Key: esphomeKey(id),
			Name: "Button " + b, Icon: "mdi:gesture-tap-button", DeviceClass: "button", EventTypes: espEventValues}})
	}
	return out
}

// nowPlaying: Titel und Interpret der laufenden Quelle (leer: nichts oder ohne Angaben).
func (s *esphomeSvc) nowPlaying() (title, artist string) {
	act := s.a.src.Active()
	if act == "" {
		return "", ""
	}
	for _, x := range s.a.src.List() {
		if x.Name == act {
			return x.Title, x.Artist
		}
	}
	return "", ""
}

// lastBoot: Start des Geräts, einmal aus der Laufzeit bestimmt (auf die Minute; sonst wechselte der Wert mit jeder
// Messung um eine Sekunde und landete jedes Mal in der Datenbank von Home Assistant).
func (s *esphomeSvc) lastBoot() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.boot.IsZero() {
		up := orZero(s.a.sysFn).UptimeSecs
		if up <= 0 {
			return "", false
		}
		if s.a.clock().Year() < 2025 { // ohne Netz gestartet: die Uhr steht noch auf 1970
			return "", false
		}
		s.boot = s.a.clock().Add(-time.Duration(up) * time.Second).Truncate(time.Minute)
	}
	return s.boot.Format(time.RFC3339), true
}

// startTimer: Zahl "Start timer" (Minuten).
func (s *esphomeSvc) startTimer(m *esphomeapi.NumberCommandRequest) {
	if mins := int(m.State + 0.5); mins >= 1 && mins <= 600 {
		s.a.sch.AddTimer("", mins*60)
	}
}

// buttonEvent: Tastendruck des Geräts als Ereignis an Home Assistant (nur an Verbindungen mit Zuständen).
func (s *esphomeSvc) buttonEvent(data map[string]any) {
	name, _ := data["button"].(string)
	val, _ := data["value"].(string)
	if !slices.Contains(espEventButtons(), name) || !slices.Contains(espEventValues, val) {
		return
	}
	s.mu.Lock()
	srv := s.srv
	s.mu.Unlock()
	if srv != nil {
		srv.Broadcast("states", &esphomeapi.EventResponse{Key: esphomeKey("button_" + name), EventType: val})
	}
}
