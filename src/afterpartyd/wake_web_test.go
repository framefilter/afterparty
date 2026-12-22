package main

import (
	"bufio"
	"bytes"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// Link: Beschreibung laden, Modell daneben (Feld "model"), Prüfsumme, nie ein Modell von anderswo.
func TestWakeImportLink(t *testing.T) {
	ta := wakeStoreSetup(t)
	model := testModel(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/w/hey_computer.json", func(rw http.ResponseWriter, r *http.Request) {
		rw.Write([]byte(`{"type":"micro","wake_word":"Hey Computer","version":2,"model":"files/hc.tflite",
"micro":{"probability_cutoff":0.9,"sliding_window_size":5,"feature_step_size":10}}`))
	})
	mux.HandleFunc("/w/files/hc.tflite", func(rw http.ResponseWriter, r *http.Request) { rw.Write(model) })
	mux.HandleFunc("/w/evil.json", func(rw http.ResponseWriter, r *http.Request) {
		rw.Write([]byte(`{"type":"micro","wake_word":"Evil","version":2,"model":"http://other.example/x.tflite",
"micro":{"probability_cutoff":0.9,"sliding_window_size":5}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if _, err := ta.importWakeLink(srv.URL+"/w/hey_computer.json", strings.Repeat("0", 64)); err == nil {
		t.Fatal("falsche Prüfsumme angenommen")
	}
	if _, err := ta.importWakeLink(srv.URL+"/w/evil.json", ""); err == nil || !strings.Contains(english(err), "next to the description") {
		t.Fatalf("Modell von anderswo: %v", err)
	}
	m, err := ta.importWakeLink(srv.URL+"/w/hey_computer.json", strings.ToUpper(sha256Of(model)))
	if err != nil || m.Name != "user_hey_computer" || m.Phrase != "Hey Computer" {
		t.Fatalf("%+v %v", m, err)
	}
}

// Hochladen über die Weboberfläche: Modell mit Wortform, Schwelle und Fenster (ohne Beschreibung).
func TestWakeUploadForm(t *testing.T) {
	ta := wakeStoreSetup(t)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("model", "Mein Wort.tflite")
	fw.Write(testModel(t))
	mw.WriteField("phrase", "Hallo Leuchtturm")
	mw.WriteField("cutoff", "0.9")
	mw.WriteField("window", "5")
	mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/voice/wake-words/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	got, err := ta.wakeRequest(req)
	if m, _ := got.(wakeModel); err != nil || m.Name != "user_hallo_leuchtturm" {
		t.Fatalf("%+v %v", got, err)
	}
	del := httptest.NewRequest(http.MethodDelete, "/api/voice/wake-words/user_hallo_leuchtturm", nil)
	if _, err := ta.wakeRequest(del); err != nil || len(storeFiles(t)) != 1 {
		t.Fatalf("gelöscht: %v %v", err, storeFiles(t))
	}
	if _, err := ta.wakeRequest(httptest.NewRequest(http.MethodDelete, "/api/voice/wake-words/hey_jarvis", nil)); err == nil {
		t.Fatal("eingebautes Modell gelöscht")
	}
}

// Speichern des Sprachbereichs behält die ausgeblendeten (eigener Weg) und schreibt für ältere Versionen ein
// eingebautes Wort.
func TestWakeVoicePutKeepsHidden(t *testing.T) {
	ta := wakeStoreSetup(t)
	ta.setWakeHidden("okay_nabu", true)
	req := httptest.NewRequest(http.MethodPut, "/api/settings/voice", strings.NewReader(`{"enabled":true,"mode":"local","port":10700,"wakeWords":["user_x","hey_jarvis"]}`))
	if err := putVoiceSettings(&webServer{app: ta.app}, req); err != nil {
		t.Fatal(err)
	}
	v := ta.st.Voice()
	if !slices.Equal(v.HiddenWakeWords, []string{"okay_nabu"}) || v.WakeWord != "hey_jarvis" {
		t.Fatalf("%+v", v)
	}
}

// Probe: auch im Modus button hört das Mikrofon 20 s auf das Wort; ein Treffer zählt und klingt, startet aber
// keinen Assistenten (keine detection, keine Pipeline an Home Assistant).
func TestWakeLiveTest(t *testing.T) {
	ta, v, c, chimes := localWakeSetup(t)
	ta.st.Update(func(s *Settings) { s.Voice.Mode = "button" })
	r := bufio.NewReader(c)
	writeWyoming(c, "run-satellite", nil, nil)
	deadline := time.Now().Add(3 * time.Second)
	for !v.Status().Connected && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if err := v.StartWakeTest("user_fehlt"); err == nil {
		t.Fatal("Probe eines fehlenden Worts")
	}
	if err := v.StartWakeTest("hey_jarvis"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-chimes:
	case <-time.After(5 * time.Second):
		t.Fatal("kein Treffer in der Probe")
	}
	st := v.Status().WakeTest
	if st == nil || st.Hits != 1 || st.Name != "hey_jarvis" || st.Peak <= 0.5 {
		t.Fatalf("Probe: %+v", st)
	}
	if typ := sentToHA(c, r); typ != "" {
		t.Fatalf("Probe schickt %s an Home Assistant", typ)
	}
}

// sentToHA: erstes Ereignis, das einen Assistenten startet oder Ton schickt ("" : keines).
func sentToHA(c net.Conn, r *bufio.Reader) string {
	c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	for {
		ev, err := readWyoming(r)
		if err != nil {
			return ""
		}
		if ev.Type == "detection" || ev.Type == "run-pipeline" || ev.Type == "audio-chunk" {
			return ev.Type
		}
	}
}
