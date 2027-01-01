package main

import (
	"math"
	"reflect"
	"testing"
	"time"

	"afterparty/esphomeapi"
)

// entityStates: Kennung -> gemeldeter Zustand, wie Home Assistant ihn bekommt
func entityStates(s *esphomeSvc) map[string]any {
	out := map[string]any{}
	for _, e := range s.entities() {
		if e.state == nil {
			continue
		}
		id := reflect.ValueOf(e.info).Elem().FieldByName("ObjectID").String()
		switch m := e.state().(type) {
		case *esphomeapi.SwitchStateResponse:
			out[id] = m.State
		case *esphomeapi.NumberStateResponse:
			out[id] = m.State
		case *esphomeapi.SelectStateResponse:
			out[id] = m.State
		}
	}
	return out
}

func number(s *esphomeSvc, id string, v float32) {
	s.command(&esphomeapi.NumberCommandRequest{Key: esphomeKey(id), State: v})
}

func toggle(s *esphomeSvc, id string, on bool) {
	s.command(&esphomeapi.SwitchCommandRequest{Key: esphomeKey(id), State: on})
}

// Schalter: Befehl aus Home Assistant -> gespeichert -> derselbe Wert zurück.
func TestSettingSwitches(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	ta.st.Update(func(st *Settings) { st.Eq.Room = []PEQBand{{Hz: 60, DB: -4, Q: 2}} })
	for _, d := range switchSettings {
		for _, on := range []bool{true, false, true} {
			toggle(s, d.id, on)
			if st := ta.st.Snapshot(); d.get(&st) != on || entityStates(s)[d.id] != on {
				t.Errorf("%s auf %v: gespeichert %v, gemeldet %v", d.id, on, d.get(&st), entityStates(s)[d.id])
			}
		}
	}
	st := ta.st.Snapshot()
	got := []bool{st.Eq.Loudness, st.Eq.Night, st.Eq.RoomOn, st.Viz.TimerRing, st.Wifi.Enabled, len(st.Eq.Room) == 1}
	if !reflect.DeepEqual(got, []bool{true, true, true, true, true, true}) {
		t.Errorf("Loudness, Nacht, Raum, Ring, WLAN, Filter noch da: %v", got)
	}
}

// Zahlen und Auswahl: jede landet in ihrem Feld, in ihren Grenzen; die übrigen bleiben.
func TestSettingNumbers(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	limits := map[string]SourceLimit{"spotify": {Max: 40}}
	ta.st.Update(func(st *Settings) { st.Sources.Limits = limits })
	number(s, "bass", 5)
	number(s, "treble", -20)
	number(s, "max_volume", 60)
	number(s, "announcement_ducking", 22.4)
	number(s, "listening_ducking", 99)
	number(s, "listening_ducking", 30)
	s.command(&esphomeapi.SelectCommandRequest{Key: esphomeKey("second_source"), State: "All play together"})
	number(s, "bass", float32(math.NaN()))
	s.command(&esphomeapi.SelectCommandRequest{Key: esphomeKey("second_source"), State: "something else"})
	st := ta.st.Snapshot()
	if want := (SourceSettings{Policy: "mix", Max: 60, DuckDB: 22, Limits: limits}); !reflect.DeepEqual(st.Sources, want) {
		t.Errorf("Quellen: %+v", st.Sources)
	}
	if st.Eq.Bass != 5 || st.Eq.Treble != -12 {
		t.Errorf("Klang: %+v", st.Eq)
	}
	e := entityStates(s)
	if st.Voice.DuckDB != 30 || e["listening_ducking"] != float32(30) {
		t.Errorf("listening: %d, %v", st.Voice.DuckDB, e["listening_ducking"])
	}
	if e["bass"] != float32(5) || e["treble"] != float32(-12) || e["max_volume"] != float32(60) || e["second_source"] != "All play together" {
		t.Errorf("gemeldet: %v", e)
	}
	for _, x := range s.entities() { // Home Assistant ließe Werte außerhalb nicht zu
		if n, ok := x.info.(*esphomeapi.ListEntitiesNumberResponse); ok && n.ObjectID == "bass" && (n.MinValue != -12 || n.MaxValue != 12) {
			t.Errorf("Bass: %v bis %v", n.MinValue, n.MaxValue)
		}
	}
}

// Derselbe Wert noch einmal: nicht gespeichert (Flash) und nicht gemeldet.
func TestSettingUnchangedNotSaved(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	n := 0
	defer ta.Listen(func(kind string, _ map[string]any) {
		if kind == "settings" {
			n++
		}
	})()
	for range 3 {
		number(s, "bass", 4)
	}
	if n != 1 {
		t.Errorf("%d mal gespeichert, erwartet 1", n)
	}
}

// "Keine Grenze" (gespeichert 0) ist in Home Assistant 100 %, in beide Richtungen; 0 % gibt es nicht.
func TestMaxVolumeEntity(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	if v := entityStates(s)["max_volume"]; v != float32(100) {
		t.Fatalf("ohne Grenze: %v", v)
	}
	for in, want := range map[float32]int{100: 0, 99: 99, 0: 1, 250: 0} {
		number(s, "max_volume", in)
		if got := ta.st.Snapshot().Sources.Max; got != want {
			t.Errorf("%v %%: gespeichert %d, erwartet %d", in, got, want)
		}
	}
}

// Eine neue Grenze senkt die Lautstärke sofort; ohne Grenze wird es nie von selbst lauter.
func TestMaxVolumeAppliesAtOnce(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	ta.vol.SetVolume(90)
	number(s, "max_volume", 40)
	for i := 0; ta.vol.level() != 40; i++ {
		if i == 200 {
			t.Fatalf("Lautstärke %d trotz Grenze 40", ta.vol.level())
		}
		time.Sleep(5 * time.Millisecond)
	}
	number(s, "max_volume", 100)
	time.Sleep(50 * time.Millisecond)
	if v := ta.vol.level(); v != 40 {
		t.Errorf("ohne Grenze: %d", v)
	}
}

// Aus heißt nur "nicht wechseln": der Wächter bleibt an (Messwerte, neu verbinden). An hebt auch einen Probelauf auf.
func TestRoamingSwitchKeepsGuard(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	toggle(s, "wifi_roaming", false)
	if w := ta.st.Snapshot().Wifi; !w.Enabled || !w.Stay {
		t.Errorf("aus: %+v", w)
	}
	ta.st.Update(func(st *Settings) { st.Wifi = WifiSettings{} })
	if toggle(s, "wifi_roaming", false); !ta.st.Snapshot().Wifi.Enabled {
		t.Error("aus bei ausgeschaltetem Wächter: er misst nicht")
	}
	ta.st.Update(func(st *Settings) { st.Wifi.Enabled, st.Wifi.DryRun = false, true })
	toggle(s, "wifi_roaming", true)
	if w := ta.st.Snapshot().Wifi; !w.Enabled || w.Stay || w.DryRun {
		t.Errorf("an: %+v", w)
	}
}

// Ohne gemessene Filter kein Schalter für die Raumkorrektur, und ein Befehl dafür bleibt ohne Wirkung.
func TestRoomCorrectionNeedsFilters(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	if _, ok := entityStates(s)["room_correction"]; ok {
		t.Error("Schalter ohne Filter")
	}
	toggle(s, "room_correction", true)
	if ta.st.Snapshot().Eq.RoomOn {
		t.Error("ohne Filter eingeschaltet")
	}
}

// Je Wecker ein Schalter; er gehört zum Wecker, nicht zu Platz oder Uhrzeit.
func TestAlarmSwitches(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	a, b := Alarm{ID: "a1", Time: "06:30", Name: "Work", Enabled: true}, Alarm{ID: "b2", Time: "09:00"}
	ta.st.Update(func(st *Settings) { st.Alarms = []Alarm{a, b} })
	e := entityStates(s)
	if e["alarm_a1"] != true || e["alarm_b2"] != false {
		t.Fatalf("gemeldet: %v", e)
	}
	b.Time = "10:00"
	ta.st.Update(func(st *Settings) { st.Alarms = []Alarm{b, a} })
	toggle(s, "alarm_b2", true)
	toggle(s, "alarm_a1", false)
	got := ta.st.Snapshot().Alarms
	b.Enabled, a.Enabled = true, false
	if !reflect.DeepEqual(got, []Alarm{b, a}) {
		t.Errorf("nach dem Schalten: %+v", got)
	}
	ta.st.Update(func(st *Settings) { st.Alarms = nil })
	if toggle(s, "alarm_a1", true); len(ta.st.Snapshot().Alarms) != 0 {
		t.Error("gelöschter Wecker wieder da")
	}
}

// Home Assistant erkennt Entitäten am Namen: er muss eindeutig sein und beim Wecker bleiben, auch in anderer Reihenfolge.
func TestAlarmNames(t *testing.T) {
	a, b, c := Alarm{ID: "12345aaaa", Time: "07:00", Name: "Alarm"}, Alarm{ID: "12345bbbb", Time: "07:00", Name: "Alarm"}, Alarm{ID: "c", Time: "06:30", Name: "Work"}
	if got := alarmEntityNames([]Alarm{a, b, c}); !reflect.DeepEqual(got, []string{"Alarm 07:00 (aaaa)", "Alarm 07:00 (bbbb)", "Alarm 06:30 Work"}) {
		t.Errorf("%q", got)
	}
	if got := alarmEntityNames([]Alarm{b, a}); !reflect.DeepEqual(got, []string{"Alarm 07:00 (bbbb)", "Alarm 07:00 (aaaa)"}) {
		t.Errorf("umgekehrt: %q", got)
	}
	list := []Alarm{{ID: "x", Time: "07:00"}, {ID: "x", Time: "08:00"}, {Time: "09:00"}}
	if err := checkAlarms(&list); err != nil || list[0].ID != "x" || list[1].ID == "x" || list[1].ID == list[2].ID || list[2].ID == "" {
		t.Errorf("doppelte Kennungen: %v %+v", err, list)
	}
}

// Ein Wecker, der klingelt oder schlummert, endet mit seinem Schalter; der eines anderen lässt ihn in Ruhe.
func TestAlarmSwitchEndsSnooze(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	a, b := Alarm{ID: "a1", Time: "06:30", Enabled: true, Source: "tone"}, Alarm{ID: "b2", Time: "09:00", Enabled: true}
	ta.st.Update(func(st *Settings) { st.Alarms = []Alarm{a, b} })
	ta.sch.ring(a, false)
	ta.sch.Snooze()
	if toggle(s, "alarm_b2", false); ta.sch.State().State != "snoozed" {
		t.Fatalf("anderer Wecker: %s", ta.sch.State().State)
	}
	if toggle(s, "alarm_a1", false); ta.sch.State().State != "idle" {
		t.Errorf("schlummert weiter: %s", ta.sch.State().State)
	}
}

// Schlüssel und (je Art) Namen aller Entitäten sind eindeutig, sonst schaltet eine die andere.
func TestEntityKeysUnique(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	ta.st.Update(func(st *Settings) {
		st.Eq.Room = []PEQBand{{Hz: 60, DB: -4, Q: 2}}
		st.Alarms = []Alarm{{ID: "a1", Time: "06:30"}, {ID: "b2", Time: "06:30", Name: "Alarm"}}
	})
	seen, names := map[uint64]string{}, map[string]bool{}
	for _, e := range s.entities() {
		v := reflect.ValueOf(e.info).Elem()
		id, key := v.FieldByName("ObjectID").String(), v.FieldByName("Key").Uint()
		if o, ok := seen[key]; ok {
			t.Errorf("%s und %s haben denselben Schlüssel", o, id)
		}
		seen[key] = id
		name := reflect.TypeOf(e.info).String() + v.FieldByName("Name").String()
		if names[name] {
			t.Errorf("Name doppelt: %s", name)
		}
		names[name] = true
	}
}
