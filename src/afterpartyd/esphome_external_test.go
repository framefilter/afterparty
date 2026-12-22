package main

import (
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"afterparty/esphomeapi"
)

// haWakeServer: Home Assistant mit einem Aktivierungswort in config/custom_wake_words (Beschreibung und Modell
// nebeneinander, wie unter /api/esphome/wake_words/). hold: erste Modellanfrage wartet, bis der Kanal schließt.
func haWakeServer(t *testing.T, model []byte, hold chan struct{}) (*httptest.Server, *atomic.Int32) {
	var gets atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/api/esphome/wake_words/hey_computer.json", func(rw http.ResponseWriter, r *http.Request) {
		rw.Write(manifestOf("hey computer", 0.97, 5))
	})
	mux.HandleFunc("/api/esphome/wake_words/hey_computer.tflite", func(rw http.ResponseWriter, r *http.Request) {
		if gets.Add(1) == 1 && hold != nil {
			<-hold
		}
		rw.Write(model)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &gets
}

func offerOf(srv *httptest.Server, model []byte) esphomeapi.VoiceAssistantExternalWakeWord {
	return esphomeapi.VoiceAssistantExternalWakeWord{ID: "hey_computer", WakeWord: "Hey Computer", TrainedLanguages: []string{"en"},
		ModelType: "micro", ModelSize: uint32(len(model)), ModelHash: sha256Of(model), URL: srv.URL + "/api/esphome/wake_words/hey_computer.json"}
}

func configWith(t *testing.T, c *esphomeapi.Client, offers ...esphomeapi.VoiceAssistantExternalWakeWord) esphomeapi.VoiceAssistantConfigurationResponse {
	t.Helper()
	c.Send(&esphomeapi.VoiceAssistantConfigurationRequest{ExternalWakeWords: offers})
	var cfg esphomeapi.VoiceAssistantConfigurationResponse
	esphomeapi.Unmarshal(expectMsg(t, c, 122), &cfg)
	return cfg
}

func offeredName(cfg esphomeapi.VoiceAssistantConfigurationResponse, id string) string {
	for _, w := range cfg.AvailableWakeWords {
		if w.ID == id {
			return w.WakeWord
		}
	}
	return ""
}

// closedSoon: der Lautsprecher trennt die Verbindung (Home Assistant verbindet neu und liest die Liste).
func closedSoon(c *esphomeapi.Client, within time.Duration) bool {
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if _, _, err := c.Recv(time.Until(deadline)); err != nil {
			return !strings.Contains(err.Error(), "timeout")
		}
	}
	return false
}

// Aktivierungswort aus Home Assistant (wie linux-voice-assistant): angeboten als "Download from HA - <Wortform>",
// unbrauchbare Angebote nicht; gewählt wird es geladen (Größe und SHA-256 vor dem Prüfen), geprüft, installiert und
// eingestellt. Danach verbindet Home Assistant zweimal neu (erst liest es die neuen Namen, dann stellt es bei nur
// einem aktiven Wort seine erste Auswahl wieder her); gemeldet werden dabei immer alle aktiven Wörter.
func TestESPHomeExternalWakeWord(t *testing.T) {
	wakeCustomDir = filepath.Join(t.TempDir(), "wake-custom") // vor dem Start des Dienstes (dessen Goroutinen lesen es)
	ta, s := esphomeSetup(t, "")
	model := testModel(t)
	srv, gets := haWakeServer(t, model, nil)
	good := offerOf(srv, model)
	bad := []esphomeapi.VoiceAssistantExternalWakeWord{good, good, good, good}
	bad[0].ID, bad[0].ModelType = "oww", "openWakeWord"
	bad[1].ID, bad[1].ModelHash = "kurz", "abc"
	bad[2].ID, bad[2].ModelSize = "riesig", 600<<10
	bad[3].ID, bad[3].URL = "datei", "file:///etc/passwd"
	c := esphomeDial(t, s)
	cfg := configWith(t, c, append([]esphomeapi.VoiceAssistantExternalWakeWord{good}, bad...)...)
	if n := offeredName(cfg, "ha_hey_computer"); n != "Download from HA - Hey Computer" || len(cfg.AvailableWakeWords) != 3 {
		t.Fatalf("Angebot: %+v", cfg.AvailableWakeWords)
	}
	c.Send(&esphomeapi.VoiceAssistantSetConfiguration{ActiveWakeWords: []string{"ha_hey_computer", "hey_jarvis"}})
	if !waitFor(func() bool { return slices.Equal(ta.st.Voice().WakeWords, []string{"ha_hey_computer", "hey_jarvis"}) }) {
		t.Fatalf("nicht eingestellt: %+v", ta.st.Voice())
	}
	if !exists(filepath.Join(wakeCustomDir, "ha", "hey_computer.ok")) || ta.st.Voice().WakeWord != "hey_jarvis" {
		t.Fatal("nicht geprüft installiert")
	}
	if !closedSoon(c, 3*time.Second) {
		t.Fatal("keine neue Verbindung nach geänderten Namen")
	}
	c = esphomeDial(t, s)
	cfg = configWith(t, c, good)
	if n := offeredName(cfg, "ha_hey_computer"); n != "Hey Computer" || len(cfg.AvailableWakeWords) != 3 {
		t.Fatalf("nach dem Laden: %+v", cfg.AvailableWakeWords)
	}
	if !closedSoon(c, 3*time.Second) {
		t.Fatal("kein zweites Neuverbinden zum Wiederherstellen der Auswahl")
	}
	c = esphomeDial(t, s)
	if cfg = configWith(t, c, good); !slices.Equal(cfg.ActiveWakeWords, []string{"ha_hey_computer", "hey_jarvis"}) {
		t.Fatalf("Wiederherstellen: aktiv %v statt beider", cfg.ActiveWakeWords)
	}
	if closedSoon(c, 1500*time.Millisecond) {
		t.Fatal("verbindet ohne Ende neu")
	}
	if cfg = configWith(t, c, good); !slices.Equal(cfg.ActiveWakeWords, []string{"ha_hey_computer", "hey_jarvis"}) {
		t.Fatalf("danach: aktiv %v", cfg.ActiveWakeWords)
	}
	if gets.Load() != 1 {
		t.Fatalf("Modell %d-mal geladen", gets.Load())
	}
}

// Passt die Prüfsumme nicht, bleibt nichts liegen und die Auswahl ändert sich nicht; eine neuere Auswahl bricht ein
// laufendes Laden ab.
func TestESPHomeExternalWakeWordRejected(t *testing.T) {
	wakeCustomDir = filepath.Join(t.TempDir(), "wake-custom")
	ta, s := esphomeSetup(t, "")
	model := testModel(t)
	srv, _ := haWakeServer(t, model, nil)
	offer := offerOf(srv, model)
	offer.ModelHash = strings.Repeat("ab", 32)
	c := esphomeDial(t, s)
	configWith(t, c, offer)
	c.Send(&esphomeapi.VoiceAssistantSetConfiguration{ActiveWakeWords: []string{"ha_hey_computer"}})
	time.Sleep(1500 * time.Millisecond)
	if v := ta.st.Voice(); slices.Contains(v.WakeWords, "ha_hey_computer") || exists(filepath.Join(wakeCustomDir, "ha", "hey_computer.tflite")) {
		t.Fatalf("falsche Prüfsumme angenommen: %+v", v)
	}

	hold := make(chan struct{})
	srv2, _ := haWakeServer(t, model, hold)
	c.Send(&esphomeapi.VoiceAssistantConfigurationRequest{ExternalWakeWords: []esphomeapi.VoiceAssistantExternalWakeWord{offerOf(srv2, model)}})
	expectMsg(t, c, 122)
	c.Send(&esphomeapi.VoiceAssistantSetConfiguration{ActiveWakeWords: []string{"ha_hey_computer"}})
	time.Sleep(200 * time.Millisecond)
	c.Send(&esphomeapi.VoiceAssistantSetConfiguration{ActiveWakeWords: []string{"okay_nabu"}})
	if !waitFor(func() bool { return slices.Equal(ta.st.Voice().WakeWords, []string{"okay_nabu"}) }) {
		t.Fatalf("neuere Auswahl: %+v", ta.st.Voice())
	}
	close(hold)
	time.Sleep(800 * time.Millisecond)
	if v := ta.st.Voice(); !slices.Equal(v.WakeWords, []string{"okay_nabu"}) {
		t.Fatalf("abgebrochenes Laden hat die neuere Auswahl überschrieben: %+v", v)
	}
}

// Dasselbe mit aioesphomeapi, dem Client von Home Assistant (tests/esphome/wake_client.py).
func TestESPHomeExternalWithAioesphomeapi(t *testing.T) {
	py := os.Getenv("ESPHOME_PY")
	if py == "" {
		t.Skip("ESPHOME_PY nicht gesetzt (tests/esphome/run.sh)")
	}
	wakeCustomDir = filepath.Join(t.TempDir(), "wake-custom") // vor dem Start des Dienstes (dessen Goroutinen lesen es)
	_, s := esphomeSetup(t, "")
	model := testModel(t)
	srv, _ := haWakeServer(t, model, nil)
	host, port, _ := net.SplitHostPort(s.Addr())
	out, err := exec.Command(py, "../../tests/esphome/wake_client.py", host, port, base64.StdEncoding.EncodeToString(s.Key()),
		srv.URL+"/api/esphome/wake_words/hey_computer.json", strconv.Itoa(len(model)), sha256Of(model)).CombinedOutput()
	t.Logf("%s", out)
	if err != nil {
		t.Fatal(err)
	}
}
