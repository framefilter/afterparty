package main

import (
	"slices"
	"testing"

	"afterparty/esphomeapi"
)

// Was früher nur MQTT bot, gibt es über ESPHome: "Läuft gerade", Timer starten und zählen, Zustand des Weckers,
// WLAN-Verlust, Start des Geräts, Klingel und Piepton, Tastendrücke als Ereignisse.
func TestESPHomeFormerMQTTEntities(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	c := esphomeDial(t, s)
	ids, keys := listEntities(t, c)
	want := map[uint16][]string{18: {"media_title", "media_artist", "alarm_state", "last_boot"},
		16: {"running_timers", "wifi_loss"}, 49: {"start_timer"}, 61: {"bell", "beep"},
		107: {"button_mic", "button_play", "button_mute", "button_bluetooth", "button_reset"}}
	for typ, w := range want {
		for _, id := range w {
			if !slices.Contains(ids[typ], id) {
				t.Errorf("Entität %s (Typ %d) fehlt: %v", id, typ, ids[typ])
			}
		}
	}
	// das Drehrad ist die Lautstärke (Mediaplayer), kein Ereignis bei jeder Raste
	if slices.Contains(ids[107], "button_volumeup") {
		t.Error("Drehrad als Ereignis")
	}
	c.Send(&esphomeapi.SubscribeStatesRequest{})
	text := map[uint32]string{}
	for _, ok := text[keys["alarm_state"]]; !ok; _, ok = text[keys["alarm_state"]] {
		var st esphomeapi.TextSensorStateResponse
		esphomeapi.Unmarshal(expectMsg(t, c, 27), &st)
		text[st.Key] = st.State
	}
	if text[keys["alarm_state"]] != "idle" {
		t.Errorf("Wecker-Zustand %q", text[keys["alarm_state"]])
	}

	c.Send(&esphomeapi.NumberCommandRequest{Key: keys["start_timer"], State: 5})
	if !waitFor(func() bool { tm := ta.st.Snapshot().Timers; return len(tm) == 1 && tm[0].Total == 300 }) {
		t.Fatalf("Timer nicht gestellt: %+v", ta.st.Snapshot().Timers)
	}
	for {
		var st esphomeapi.SensorStateResponse
		esphomeapi.Unmarshal(expectMsg(t, c, 25), &st)
		if st.Key == keys["running_timers"] && st.State == 1 {
			break
		}
	}

	ta.app.runButton("mic", "double", ta.st.Snapshot())
	var ev esphomeapi.EventResponse
	esphomeapi.Unmarshal(expectMsg(t, c, 108), &ev)
	if ev.Key != keys["button_mic"] || ev.EventType != "double" {
		t.Fatalf("Ereignis %+v", ev)
	}

	c.Send(&esphomeapi.ButtonCommandRequest{Key: keys["bell"]})
	waitChime(t, ta)
}
