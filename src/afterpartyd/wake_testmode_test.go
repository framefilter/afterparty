package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Testmodus für Aktivierungswörter: bis zu 2 h hört das Mikrofon auf die genannten Wörter, zählt Treffer je Wort und
// protokolliert sie, startet aber nie einen Assistenten (kein detection, keine Pipeline, kein Ton an Home Assistant)
// und klingt nur auf Wunsch. Für Fehlalarm-Messungen (Radio über den Lautsprecher) und eigene Modelle.
func TestWakeTestModeCountsWithoutAssistant(t *testing.T) {
	// "Hey Jarvis" erst nach dem Start des Testmodus: sonst erkennt ihn je nach Tempo noch der normale Betrieb (mit Klang)
	hold := filepath.Join(t.TempDir(), "hold")
	os.WriteFile(hold, nil, 0o644)
	t.Setenv("MIC_HOLD", hold)
	_, v, l, chimes := localWakeSetup(t)
	addNabu(t)
	connectHA(v, l)
	if err := v.StartWakeTestMode([]string{"hey_jarvis", "okay_nabu"}, time.Hour, false); err != nil {
		t.Fatal(err)
	}
	if w := v.listenWords(v.settings()); !slices.Equal(w, []string{"hey_jarvis", "okay_nabu"}) {
		t.Fatalf("hört auf %v", w)
	}
	os.Remove(hold)
	st := firstTestHit(v)
	if st == nil || st.PerWord["hey_jarvis"] < 1 || st.Hits != st.PerWord["hey_jarvis"]+st.PerWord["okay_nabu"] || st.Left < 3500 ||
		!slices.Equal(st.Words, []string{"hey_jarvis", "okay_nabu"}) {
		t.Fatalf("Testmodus: %+v", st)
	}
	select {
	case <-chimes:
		t.Fatal("Klang ohne chime")
	case <-time.After(300 * time.Millisecond):
	}
	if sent := l.sent(); len(sent) > 0 {
		t.Fatalf("Testmodus schickt %v an Home Assistant", sent)
	}
	v.StopWakeTest()
	if v.Status().WakeTest != nil || !slices.Equal(v.listenWords(v.settings()), []string{"hey_jarvis"}) {
		t.Fatalf("nach dem Ende: %+v, %v", v.Status().WakeTest, v.listenWords(v.settings()))
	}
}

func TestWakeTestModeLimits(t *testing.T) {
	_, v, l, _ := localWakeSetup(t)
	addNabu(t)
	connectHA(v, l)
	for _, tc := range []struct {
		words []string
		d     time.Duration
	}{{nil, time.Hour}, {[]string{"user_fehlt"}, time.Hour}, {[]string{"hey_jarvis"}, 3 * time.Hour},
		{[]string{"hey_jarvis"}, 0}, {[]string{"hey_jarvis", "hey_jarvis", "okay_nabu"}, time.Hour}} {
		if err := v.StartWakeTestMode(tc.words, tc.d, false); err == nil {
			t.Errorf("angenommen: %v %v", tc.words, tc.d)
		}
	}
}

// POST /api/voice/wake-test {"words": [...], "minutes": N, "chime": false} startet, DELETE beendet.
func TestWakeTestModeAPI(t *testing.T) {
	ta, v, l, _ := localWakeSetup(t)
	addNabu(t)
	connectHA(v, l)
	req := httptest.NewRequest(http.MethodPost, "/api/voice/wake-test", strings.NewReader(`{"words":["okay_nabu"],"minutes":90}`))
	if err := ta.wakeTestRequest(req); err != nil {
		t.Fatal(err)
	}
	if st := v.Status().WakeTest; st == nil || st.Left < 90*60-5 || !slices.Equal(st.Words, []string{"okay_nabu"}) || st.Chime {
		t.Fatalf("gestartet: %+v", st)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/voice/wake-test", strings.NewReader(`{"words":["okay_nabu"],"minutes":500}`))
	if err := ta.wakeTestRequest(req); err == nil {
		t.Fatal("500 Minuten angenommen")
	}
	if err := ta.wakeTestRequest(httptest.NewRequest(http.MethodDelete, "/api/voice/wake-test", nil)); err != nil || v.Status().WakeTest != nil {
		t.Fatalf("beenden: %v %+v", err, v.Status().WakeTest)
	}
}

// addNabu: zweites eingebautes Wort für die Tests (das Modell von hey_jarvis unter anderem Namen).
func addNabu(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(wakeDir, "hey_jarvis.tflite"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(wakeDir, "okay_nabu.tflite"), b, 0o644)
	os.WriteFile(filepath.Join(wakeDir, "okay_nabu.json"), []byte(`{"type":"micro","wake_word":"Okay Nabu",
"model":"okay_nabu.tflite","trained_languages":["en"],"version":2,"micro":{"probability_cutoff":0.97,"sliding_window_size":5}}`), 0o644)
	wakeGen.Add(1) // neben dem Speicher abgelegt: den Katalog neu lesen lassen
}

// firstTestHit: Status des Testmodus nach dem ersten Treffer (höchstens 5 s).
func firstTestHit(v *voiceSat) *wakeTestStatus {
	deadline := time.Now().Add(5 * time.Second)
	for (v.Status().WakeTest == nil || v.Status().WakeTest.Hits == 0) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	return v.Status().WakeTest
}
