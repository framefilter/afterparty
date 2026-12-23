package main

import (
	"strings"
)

// Prüfungen der Briefing- und Home-Assistant-Einstellungen; die Typen stehen in briefing.go.

const (
	briefMaxItems = 20
	briefMaxDays  = 7
)

// check prüft einen Baustein; Kalender und Podcast brauchen, wenn aktiv, eine Adresse.
func (it *BriefItem) check(n int) error {
	if !briefTypes[it.Type] {
		return uiErrorf("item %d: unknown type %q", "Baustein %d: unbekannte Art %q", n, it.Type)
	}
	needsURL := (it.Type == "calendar" || it.Type == "podcast") && it.On
	if needsURL && !(isHTTPURL(it.URL) || strings.HasPrefix(it.URL, "webcal://")) {
		return uiErrorf("item %d (%s): address required", "Baustein %d (%s): Adresse nötig", n, it.Name)
	}
	it.Days = clamp(it.Days, 0, briefMaxDays)
	return nil
}

// check setzt die Sprache, prüft Ort, Bausteine, dann die Ausgabe. Bausteine entfernter Arten fallen still weg.
func (v *BriefingSettings) check() error {
	v.Items = dropRemovedBriefItems(v.Items)
	v.Lang = briefLang(v.Lang)
	if v.Clock != "" && v.Clock != "12" && v.Clock != "24" {
		return uiErrorf("spoken time: 12 or 24 hours", "gesprochene Uhrzeit: 12 oder 24 Stunden")
	}
	if v.Units != "" && v.Units != "metric" && v.Units != "imperial" {
		return uiErrorf("weather units: metric or imperial", "Einheiten fürs Wetter: metric oder imperial")
	}
	if v.Lat < -90 || v.Lat > 90 || v.Lon < -180 || v.Lon > 180 {
		return uiErrorf("location: invalid coordinates", "Ort: Koordinaten ungültig")
	}
	if len(v.Items) > briefMaxItems {
		return uiErrorf("at most %d items", "höchstens %d Bausteine", briefMaxItems)
	}
	for i := range v.Items {
		if err := v.Items[i].check(i + 1); err != nil {
			return err
		}
	}
	return v.checkOutput()
}

// checkOutput prüft Sprachausgabe und Folge-Quelle.
func (v *BriefingSettings) checkOutput() error {
	if v.TTS != "" && v.TTS != "ha" && v.TTS != "url" {
		return uiErrorf("speech output: ha, url or empty", "Sprachausgabe: ha, url oder leer")
	}
	if v.TTS == "url" && !strings.Contains(v.TTSURL, "{text}") {
		return uiErrorf("speech output: address needs {text}", "Sprachausgabe: Adresse braucht {text}")
	}
	if v.Then != "" && !strings.HasPrefix(v.Then, "radio:") {
		return uiErrorf("afterwards: empty or radio:<number>", "danach: leer oder radio:<Nummer>")
	}
	return nil
}

// check schneidet Leerraum und Schrägstriche am Ende der Adresse ab.
func (v *HASettings) check() error {
	v.URL = strings.TrimRight(strings.TrimSpace(v.URL), "/")
	if v.URL != "" && !isHTTPURL(v.URL) {
		return uiErrorf("Home Assistant: address with http:// or https://", "Home Assistant: Adresse mit http:// oder https://")
	}
	if v.Link != "" && v.Link != "legacy" && v.Link != "esphome" { // "legacy" eine Version lang angenommen
		return uiErrorf("connection: esphome", "Anbindung: esphome")
	}
	v.Link = "esphome"
	return nil
}
