package main

import "encoding/json"

// Schlüssel "read" (Prometheus, Skripte): nur diese Adressen, nur lesen, und Status und Einstellungen nur in einer
// Ansicht aus ausdrücklich erlaubten Feldern (readStatusSpec, readSettingsSpec). Ein neues Feld oder eine neue Adresse
// bleibt für sie verborgen, bis es hier steht (TestReadView*, TestRoutesTable). Keine Adressen, Zugangsdaten, Orte,
// Netznamen oder Inhalte privater Quellen.
var readKeyRoutes = map[string]bool{"/metrics": true, "/api/status": true, "/api/settings": true}

// spec: true = Wert so übernehmen (nur für Zahlen, Schalter und erlaubte Texte), map = nur diese Unterfelder; bei
// Listen gilt die map für jedes Element.
var readStatusSpec = map[string]any{
	"name": true, "version": true, "volume": true, "muted": true, "volumeKnown": true, "wamp": true,
	"player":    map[string]any{"kind": true, "name": true, "state": true, "title": true},
	"alarm":     map[string]any{"active": true, "name": true, "state": true, "snoozeUntil": true},
	"nextAlarm": true, "nextAlarmName": true,
	"timers": map[string]any{"id": true, "name": true, "end": true, "total": true, "left": true, "ringing": true, "paused": true},
	"wifi": map[string]any{"freq": true, "rssi": true, "linkMbps": true, "state": true, "lossPct": true, "rttMs": true,
		"txFailPct": true, "beaconLossPct": true, "good": true},
	"sys": map[string]any{"tempC": true, "uptimeSecs": true, "load1": true, "memTotalMB": true, "memFreeMB": true,
		"dataFreeMB": true, "dataSizeMB": true,
		"services": map[string]any{"name": true, "running": true, "enabled": true, "fails": true, "restarts": true, "failing": true}},
	"now": true, "timezone": true, "activeSource": true, "sleepSecs": true, "briefing": true, "mqtt": true,
	"sources": map[string]any{"name": true, "state": true, "title": true, "artist": true, "album": true, "since": true, "muted": true},
}

var readSettingsSpec = map[string]any{
	"version": true,
	"settings": map[string]any{
		"timezone": true,
		"radio":    map[string]any{"name": true},
		"alarms": map[string]any{"id": true, "name": true, "time": true, "days": true, "enabled": true, "volume": true,
			"snoozeMin": true, "maxMins": true},
		"timers": map[string]any{"id": true, "name": true, "end": true, "total": true},
	},
}

// readView: v (über JSON) auf die erlaubten Felder beschnitten
func readView(v any, spec map[string]any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return map[string]any{}
	}
	var m any
	if json.Unmarshal(b, &m) != nil {
		return map[string]any{}
	}
	return pickAllowed(m, spec)
}

func pickAllowed(v any, spec any) any {
	if spec == true {
		return v
	}
	sp, ok := spec.(map[string]any)
	if !ok {
		return nil
	}
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, s := range sp {
			if val, ok := x[k]; ok {
				out[k] = pickAllowed(val, s)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = pickAllowed(e, sp)
		}
		return out
	}
	return nil
}
