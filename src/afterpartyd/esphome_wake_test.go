package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"afterparty/esphomeapi"
)

// voiceConfigOf: Konfiguration, wie Home Assistant sie liest.
func voiceConfigOf(t *testing.T, c *esphomeapi.Client) esphomeapi.VoiceAssistantConfigurationResponse {
	t.Helper()
	c.Send(&esphomeapi.VoiceAssistantConfigurationRequest{})
	var cfg esphomeapi.VoiceAssistantConfigurationResponse
	esphomeapi.Unmarshal(expectMsg(t, c, 122), &cfg)
	return cfg
}

// Zwei Wörter wie in Home Assistant (wake_word und wake_word_2, je ein Assistent): beide hören, die Anfrage nennt
// das Wort, das gefallen ist, damit Home Assistant den passenden Assistenten wählt. okay_nabu ist hier so
// eingestellt, dass es auf die Aufnahme nicht anspricht; gesprochen wird "Hey Jarvis", das zweite Wort.
func TestESPHomeTwoWakeWords(t *testing.T) {
	ta, s := esphomeSetup(t, "sleep 0.3; cat "+micWithJarvis(t)+"; while :; do head -c 2048 /dev/zero; sleep 0.02; done")
	os.WriteFile(filepath.Join(wakeDir, "okay_nabu.json"), []byte(`{"wake_word":"Okay Nabu","trained_languages":["en"],
"micro":{"probability_cutoff":0.999,"sliding_window_size":100}}`), 0o644)
	c := esphomeDial(t, s)
	c.Send(&esphomeapi.VoiceAssistantSetConfiguration{ActiveWakeWords: []string{"okay_nabu", "hey_jarvis", "okay_nabu"}})
	if !waitFor(func() bool {
		return strings.Contains(jsonText(ta.st.Snapshot().Voice), `"hey_jarvis"`) &&
			strings.Contains(jsonText(ta.st.Snapshot().Voice), `"okay_nabu"`)
	}) {
		t.Fatalf("zwei Wörter nicht übernommen: %s", jsonText(ta.st.Snapshot().Voice))
	}
	cfg := voiceConfigOf(t, c)
	if cfg.MaxActiveWakeWords != 2 || !slices.Equal(cfg.ActiveWakeWords, []string{"okay_nabu", "hey_jarvis"}) {
		t.Fatalf("Konfiguration: höchstens %d, aktiv %v", cfg.MaxActiveWakeWords, cfg.ActiveWakeWords)
	}
	c.Send(&esphomeapi.SubscribeVoiceAssistantRequest{Subscribe: true, Flags: esphomeapi.VoiceSubscribeAPIAudio})
	if req := awaitRequest(t, c); req.WakeWordPhrase != "Hey Jarvis" {
		t.Fatalf("Anfrage nennt %q, nicht das gefallene zweite Wort", req.WakeWordPhrase)
	}
}

// A second client that takes the voice assistant and leaves gives it back to Home Assistant, which is still connected.
func TestESPHomeVoiceGoesBack(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	sub := &esphomeapi.SubscribeVoiceAssistantRequest{Subscribe: true, Flags: esphomeapi.VoiceSubscribeAPIAudio}
	owner := func() voiceLink { ta.voice.mu.Lock(); defer ta.voice.mu.Unlock(); return ta.voice.active }
	c := esphomeDial(t, s)
	c.Send(sub)
	if !waitFor(func() bool { return owner() != nil }) {
		t.Fatal("not subscribed")
	}
	first := owner()
	other := esphomeDial(t, s)
	other.Send(sub)
	if !waitFor(func() bool { return owner() != first }) {
		t.Fatal("the newest does not get it")
	}
	other.Close()
	if !waitFor(func() bool { l, ok := owner().(*esphomeLink); return ok && l.c == first.(*esphomeLink).c }) {
		t.Fatal("deaf although Home Assistant is connected")
	}
	c.Close()
	if !waitFor(func() bool { return owner() == nil }) {
		t.Fatal("still connected")
	}
}

// Both leave at the same moment: nobody is left, and no closed connection may get the voice assistant back.
func TestESPHomeVoiceBothLeave(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	v := ta.voice
	for i := range 300 {
		a, b := &esphomeapi.Conn{}, &esphomeapi.Conn{}
		s.voice.mu.Lock()
		s.voice.link, s.voice.others = &esphomeLink{s: s, c: b}, []*esphomeLink{{s: s, c: a}}
		l := s.voice.link
		s.voice.mu.Unlock()
		v.mu.Lock()
		v.active = l
		v.mu.Unlock()
		var wg sync.WaitGroup
		for _, c := range []*esphomeapi.Conn{a, b} {
			wg.Add(1)
			go func() { defer wg.Done(); s.voiceClosed(c) }()
		}
		wg.Wait()
		s.voice.mu.Lock()
		left := s.voice.link != nil || len(s.voice.others) > 0
		s.voice.mu.Unlock()
		v.mu.Lock()
		left = left || v.active != nil
		v.mu.Unlock()
		if left {
			t.Fatalf("round %d: a closed connection has the voice assistant", i)
		}
	}
}

// "No wake word" in Home Assistant (leere Liste): keine Erkennung, das Mikrofon bleibt zu, gemeldet wird keines,
// auch nach einem Neustart. Unbekannte Wörter allein ändern nichts; ein Wort schaltet die Erkennung wieder ein.
func TestESPHomeNoWakeWord(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	c := esphomeDial(t, s)
	c.Send(&esphomeapi.SubscribeVoiceAssistantRequest{Subscribe: true, Flags: esphomeapi.VoiceSubscribeAPIAudio})
	if !waitFor(func() bool { _, _, ok := ta.voice.level(); return ok }) {
		t.Fatal("Mikrofon läuft im Modus local nicht")
	}
	c.Send(&esphomeapi.VoiceAssistantSetConfiguration{ActiveWakeWords: []string{}})
	if !waitFor(func() bool { _, _, ok := ta.voice.level(); return !ok }) {
		t.Fatal("ohne Aktivierungswort läuft das Mikrofon weiter")
	}
	time.Sleep(1500 * time.Millisecond)
	if _, _, ok := ta.voice.level(); ok {
		t.Fatal("ohne Aktivierungswort öffnet sich das Mikrofon wieder")
	}
	if cfg := voiceConfigOf(t, c); len(cfg.ActiveWakeWords) != 0 || len(cfg.AvailableWakeWords) != 2 {
		t.Fatalf("Konfiguration ohne Wort: aktiv %v, verfügbar %d", cfg.ActiveWakeWords, len(cfg.AvailableWakeWords))
	}
	again := loadStore(ta.st.path).Snapshot().Voice
	if got := (&esphomeSvc{a: &app{st: loadStore(ta.st.path)}}).voiceConfig(); len(got.ActiveWakeWords) != 0 {
		t.Fatalf("nach dem Neustart wieder aktiv: %v (%s)", got.ActiveWakeWords, jsonText(again))
	}
	c.Send(&esphomeapi.VoiceAssistantSetConfiguration{ActiveWakeWords: []string{"unbekannt"}})
	time.Sleep(300 * time.Millisecond)
	if cfg := voiceConfigOf(t, c); len(cfg.ActiveWakeWords) != 0 {
		t.Fatalf("unbekanntes Wort hat etwas geändert: %v", cfg.ActiveWakeWords)
	}
	c.Send(&esphomeapi.VoiceAssistantSetConfiguration{ActiveWakeWords: []string{"okay_nabu"}})
	if !waitFor(func() bool { _, _, ok := ta.voice.level(); return ok }) {
		t.Fatal("mit Wort wieder eingeschaltet: Mikrofon bleibt zu")
	}
	if cfg := voiceConfigOf(t, c); !slices.Equal(cfg.ActiveWakeWords, []string{"okay_nabu"}) {
		t.Fatalf("wieder eingeschaltet: aktiv %v", cfg.ActiveWakeWords)
	}
}

// Nach einem Update prüft der Start eigene Wörter neu; bis dahin sind sie nicht verwendbar. Home Assistant bekommt die
// Konfiguration erst nach der Prüfung und in jedem Handschlag alle aktiven Wörter: fehlt eines einmal, fällt seine
// Auswahl auf "No wake word", und die zweite stellt Home Assistant nie selbst wieder her (bei der nächsten Änderung
// schickte es das Wort nicht mehr mit).
func TestESPHomeWakeWordsAfterUpdate(t *testing.T) {
	wakeCustomDir = filepath.Join(t.TempDir(), "wake-custom") // vor dem Start des Dienstes (dessen Goroutinen lesen es)
	ta, s := esphomeSetup(t, "")
	ta.version = "v1.0.4-200"
	if _, err := ta.installWake("user", "my_word", manifestOf("my_word", 0.97, 5), testModel(t)); err != nil {
		t.Fatal(err)
	}
	ta.setWakeSlots([]string{"hey_jarvis", "user_my_word"})
	time.Sleep(haReconnectDelay + 500*time.Millisecond) // Neuverbinden nach dem Installieren vorbei
	s.ext.mu.Lock()
	s.ext.reload = reloadNone // wie nach einem Neustart
	s.ext.mu.Unlock()
	ta.version = "v1.0.4-201"
	wakeGen.Add(1)
	old := wakeCheckCmd
	t.Cleanup(func() {
		ta.wakeChecked.wait(5 * time.Second)
		wakeCheckCmd = old
	})
	wakeCheckCmd = func(ctx context.Context, dir, name string) *exec.Cmd { // langsame Prüfung, wie auf dem Lautsprecher
		c := old(ctx, dir, name)
		slow := exec.CommandContext(ctx, "sh", append([]string{"-c", `sleep 0.5; exec "$@"`, "sh"}, c.Args...)...)
		slow.Env = c.Env
		return slow
	}
	both := []string{"hey_jarvis", "user_my_word"}
	ta.startWakeRecheck()
	c := esphomeDial(t, s)
	if cfg := voiceConfigOf(t, c); !slices.Equal(cfg.ActiveWakeWords, both) || offeredName(cfg, "user_my_word") != "my_word" {
		t.Fatalf("erster Handschlag nach dem Update: aktiv %v, angeboten %+v", cfg.ActiveWakeWords, cfg.AvailableWakeWords)
	}
	n := 1
	for ; closedSoon(c, 2500*time.Millisecond) && n < 5; n++ {
		c = esphomeDial(t, s)
		if cfg := voiceConfigOf(t, c); !slices.Equal(cfg.ActiveWakeWords, both) {
			t.Fatalf("Handschlag %d: aktiv %v statt beider", n+1, cfg.ActiveWakeWords)
		}
	}
	if n > 1 { // Namen und Verfügbarkeit gleich geblieben: kein Neuverbinden (M-1)
		t.Fatalf("%d Verbindungen nach dem Update, obwohl sich kein Name geändert hat", n)
	}
}

// Fällt ein Wort bei einer späteren Prüfung durch, ändert sich die Liste, die Home Assistant schon hat: dann verbindet
// es neu, um sie zu lesen.
func TestESPHomeReconnectWhenRecheckFails(t *testing.T) {
	wakeCustomDir = filepath.Join(t.TempDir(), "wake-custom")
	ta, s := esphomeSetup(t, "")
	if _, err := ta.installWake("user", "my_word", manifestOf("my_word", 0.97, 5), testModel(t)); err != nil {
		t.Fatal(err)
	}
	ta.setWakeSlots([]string{"hey_jarvis", "user_my_word"})
	time.Sleep(haReconnectDelay + 500*time.Millisecond)
	c := esphomeDial(t, s)
	if cfg := voiceConfigOf(t, c); offeredName(cfg, "user_my_word") != "my_word" {
		t.Fatalf("angeboten %+v", cfg.AvailableWakeWords)
	}
	old := wakeCheckCmd
	t.Cleanup(func() { wakeCheckCmd = old })
	wakeCheckCmd = func(ctx context.Context, dir, name string) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", "exit 2")
	}
	ta.recheckWake("user_my_word")
	if !closedSoon(c, 2500*time.Millisecond) {
		t.Fatal("Wort fiel bei der Prüfung durch, Home Assistant verbindet nicht neu")
	}
}
