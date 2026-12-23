package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Jede Quelle braucht eine Beschriftung in core.js.
func TestSourceLabelsInWeb(t *testing.T) {
	b, err := os.ReadFile("web/core.js")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`const SRC = \{(.*?)\};`).FindSubmatch(b)
	if m == nil {
		t.Fatal("SRC in core.js nicht gefunden")
	}
	labels := map[string]bool{}
	for _, x := range regexp.MustCompile(`(?:^|[,{ ])([a-z]+):`).FindAllSubmatch(m[1], -1) {
		labels[string(x[1])] = true
	}
	for _, n := range allSourceNames {
		if !labels[n] {
			t.Errorf("core.js SRC ohne Beschriftung für %q", n)
		}
	}
}

// Briefing und Raumeinmessung erscheinen wie Empfänger in "was spielt gerade" und in den Messwerten.
func TestBriefingListedAndMetered(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	ta.src.Update("briefing", "playing", nil)

	found := false
	for _, s := range ta.src.List() {
		found = found || s.Name == "briefing"
	}
	if !found {
		t.Fatalf("briefing fehlt in List(): %+v", ta.src.List())
	}

	// Statusquellen wie in TestMetricsFormat, damit writeMetrics ohne Gerät läuft
	ta.sysFn = func() sysStatus { return sysStatus{} }
	ta.svcFn = func() []serviceInfo { return nil }
	ta.clkFn = func() clockStatus { return clockStatus{} }
	ta.wifiFn = func() wifiStatus { return wifiStatus{} }
	ta.btFn = func() btState { return btState{} }
	ta.logs = newLogHub(nil)
	var out strings.Builder
	(&webServer{app: ta.app}).writeMetrics(&out)
	want := `afterparty_source_playing{source="briefing"} 1`
	if !strings.Contains(out.String(), want) {
		t.Fatalf("Messwert %q fehlt", want)
	}
}
