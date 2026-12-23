package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Vorgaben einer neuen Installation ohne regionale Annahmen: Zeitzone UTC, keine nationalen Sender, Briefing auf
// Englisch mit Begrüßung, Wetter, einem Kalender und internationalen Nachrichten.
func TestNeutralDefaults(t *testing.T) {
	d := defaultSettings()
	if d.Timezone != "UTC" {
		t.Errorf("Zeitzone %s", d.Timezone)
	}
	var names []string
	for _, r := range d.Radio {
		names = append(names, r.Name)
	}
	if got := strings.Join(names, ", "); got != "SomaFM Groove Salad, Radio Paradise" {
		t.Errorf("Sender: %s", got)
	}
	b := d.Briefing
	if b.Lang != "en" {
		t.Errorf("Sprache %s", b.Lang)
	}
	var items []string
	for _, it := range b.Items {
		items = append(items, it.Type+":"+it.Name)
	}
	if got := strings.Join(items, " "); got != "greeting: weather: calendar:Calendar podcast:BBC Global News Podcast" {
		t.Errorf("Bausteine: %s", got)
	}
	if !b.Items[0].On || !b.Items[1].On || b.Items[2].On || !b.Items[3].On || b.Items[3].URL != podcastPresets[0].URL {
		t.Errorf("an/aus: %+v", b.Items)
	}
	if s := mergeDefaults(Settings{}); s.Timezone != "UTC" || s.Briefing.Lang != "en" {
		t.Errorf("leere Datei: %s %s", s.Timezone, s.Briefing.Lang)
	}
}

// Sprache des Briefings: de und en bleiben, alles andere (leer, unbekannt) wird Englisch.
func TestBriefingLangFallback(t *testing.T) {
	for in, want := range map[string]string{"": "en", "fr": "en", "en": "en", "de": "de"} {
		v := BriefingSettings{Lang: in}
		if err := v.check(); err != nil || v.Lang != want {
			t.Errorf("%q: %q %v, erwartet %q", in, v.Lang, err, want)
		}
	}
	ta := newTestApp(t, "2026-10-05 07:00:00")
	b := newBriefing(ta.app)
	ta.st.Update(func(s *Settings) {
		s.Briefing = BriefingSettings{Lang: "", Items: []BriefItem{{Type: "greeting", On: true}}}
	})
	if segs := b.Build(ta.sch.Now(), false); len(segs) != 1 || !strings.HasPrefix(segs[0].Text, "Good morning.") {
		t.Errorf("ohne Sprache: %+v", segs)
	}
}

// Beim Start übernimmt afterpartyd die Zeitzone aus der Konfiguration (TIMEZONE, vom Installer), solange die
// Einstellung leer ist oder die Vorgabe (UTC) trägt. Eine gewählte Zone bleibt, auch Europe/Berlin (früher die
// Vorgabe und deshalb überschrieben).
func TestStartupTimezone(t *testing.T) {
	for _, c := range []struct{ stored, config, want string }{
		{"", "America/Chicago", "America/Chicago"},
		{"UTC", "America/Chicago", "America/Chicago"},
		{"Europe/Berlin", "America/Chicago", "Europe/Berlin"},
		{"Asia/Tokyo", "America/Chicago", "Asia/Tokyo"},
		{"UTC", "", "UTC"},
	} {
		st := loadStore(filepath.Join(t.TempDir(), "afterpartyd.json"))
		st.S.Timezone = c.stored
		adoptConfigTimezone(st, c.config)
		if got := st.Snapshot().Timezone; got != c.want {
			t.Errorf("gespeichert %q, Konfiguration %q: %q, erwartet %q", c.stored, c.config, got, c.want)
		}
	}
}
