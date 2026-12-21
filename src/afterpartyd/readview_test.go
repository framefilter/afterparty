package main

import (
	"encoding/json"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// fillStrings: jedes Textfeld (auch in Listen und Maps) bekommt "S:<Pfad>", damit sichtbar wird, welches Feld eine
// Ansicht durchlässt. Listen bekommen ein Element, Maps einen Schlüssel "k".
func fillStrings(v reflect.Value, path string) {
	switch v.Kind() {
	case reflect.String:
		v.SetString("S:" + path)
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < v.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() || !v.Field(i).CanSet() {
				continue
			}
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			if name == "-" {
				continue
			}
			p := path
			if !f.Anonymous {
				if name == "" {
					name = f.Name
				}
				p = strings.TrimPrefix(path+"."+name, ".")
			}
			fillStrings(v.Field(i), p)
		}
	case reflect.Slice:
		s := reflect.MakeSlice(v.Type(), 1, 1)
		fillStrings(s.Index(0), path)
		v.Set(s)
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String {
			return
		}
		m := reflect.MakeMap(v.Type())
		e := reflect.New(v.Type().Elem()).Elem()
		if e.Kind() == reflect.Interface {
			e = reflect.ValueOf("S:" + path + ".k")
		} else {
			fillStrings(e, path+".k")
		}
		m.SetMapIndex(reflect.ValueOf("k"), e)
		v.Set(m)
	case reflect.Pointer:
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		fillStrings(v.Elem(), path)
	}
}

// leaked: Pfade der Markierungen, die in der Ansicht stehen
func leaked(view any) []string {
	b, _ := json.Marshal(view)
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`"S:([^"]*)"`).FindAllStringSubmatch(string(b), -1) {
		seen[m[1]] = true
	}
	var out []string
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// Wörter, die auf Adressen, Zugangsdaten oder Orte deuten: so ein Feld darf nie in die Ansicht für Schlüssel "read"
var sensitiveField = regexp.MustCompile(`(?i)url|host|user|token|key|pass|secret|addr|email|domain|ssid|gateway|place|lat|lon|server|text|mac|ip$|path|file`)

func checkReadView(t *testing.T, what string, view any, allowed []string) {
	t.Helper()
	ok := map[string]bool{}
	for _, a := range allowed {
		ok[a] = true
		if sensitiveField.MatchString(a[strings.LastIndex(a, ".")+1:]) {
			t.Errorf("%s: erlaubtes Feld %q sieht nach Adresse oder Zugangsdaten aus", what, a)
		}
	}
	for _, p := range leaked(view) {
		if !ok[p] {
			t.Errorf("%s: Feld %q erreicht die Ansicht für Schlüssel \"read\", ohne erlaubt zu sein", what, p)
		}
	}
}

// M-3: Die Ansicht für Schlüssel "read" entsteht aus einer Liste erlaubter Felder; jedes neue Feld bleibt
// verborgen, bis es hier ausdrücklich steht.
func TestReadViewSettingsAllowList(t *testing.T) {
	var s Settings
	fillStrings(reflect.ValueOf(&s).Elem(), "settings")
	view := readView(map[string]any{"settings": s, "version": "S:version"}, readSettingsSpec)
	checkReadView(t, "settings", view, []string{"version", "settings.timezone", "settings.radio.name",
		"settings.alarms.id", "settings.alarms.name", "settings.alarms.time", "settings.timers.id", "settings.timers.name"})
}

func TestReadViewStatusAllowList(t *testing.T) {
	var s statusResp
	fillStrings(reflect.ValueOf(&s).Elem(), "")
	s.Player = map[string]any{"kind": "S:player.kind", "name": "S:player.name", "state": "S:player.state",
		"title": "S:player.title", "url": "S:player.url"}
	view := readView(s, readStatusSpec)
	checkReadView(t, "status", view, []string{"name", "version", "player.kind", "player.name", "player.state",
		"player.title", "alarm.name", "alarm.state", "nextAlarm", "nextAlarmName", "timers.id", "timers.name",
		"wifi.state", "sys.services.name", "now", "timezone", "activeSource", "sources.name", "sources.state",
		"sources.title", "sources.artist", "sources.album"})
}
