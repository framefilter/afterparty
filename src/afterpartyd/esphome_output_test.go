package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"afterparty/esphomeapi"
)

// Sprachausgaben über die ESPHome-API: Home Assistant erfährt das Ende der Antwort (VoiceAssistantAnnounceFinished),
// Antworten und Durchsagen spielen nie gleichzeitig, das Aktivierungswort stoppt Durchsagen und klingelnde Timer.

const msgAnnounceFinished = 120

// playLog: Wiedergaben schreiben Anfang und Ende in eine Datei (name-start, name-end).
type playLog string

func newPlayLog(t *testing.T) playLog { return playLog(filepath.Join(t.TempDir(), "plays")) }

func (p playLog) cmd(name string, secs string) func(string) *exec.Cmd {
	return func(string) *exec.Cmd {
		return exec.Command("sh", "-c", "echo "+name+"-start >> "+string(p)+"; cat >/dev/null; sleep "+secs+
			"; echo "+name+"-end >> "+string(p)+"; echo 'Got EOS'")
	}
}

func (p playLog) String() string {
	b, _ := os.ReadFile(string(p))
	return strings.Join(strings.Fields(string(b)), " ")
}

func mediaServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "fehlt") {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, "audio")
	}))
	t.Cleanup(srv.Close)
	return srv
}

// heardQuestion: Aktivierungswort erkannt, Home Assistant hat die Frage verstanden.
func heardQuestion(t *testing.T, ta *testApp, c *esphomeapi.Client) {
	t.Helper()
	c.Send(&esphomeapi.SubscribeVoiceAssistantRequest{Subscribe: true, Flags: esphomeapi.VoiceSubscribeAPIAudio})
	awaitRequest(t, c)
	c.Send(&esphomeapi.VoiceAssistantResponse{})
	c.Send(&esphomeapi.VoiceAssistantEventResponse{EventType: esphomeapi.VoiceEventRunStart})
	c.Send(&esphomeapi.VoiceAssistantEventResponse{EventType: esphomeapi.VoiceEventSTTEnd,
		Data: []esphomeapi.VoiceAssistantEventData{{Name: "text", Value: "wie spät ist es"}}})
	if !waitFor(func() bool { return ta.voice.Status().State == "thinking" }) {
		t.Fatalf("nach dem Text: %+v", ta.voice.Status())
	}
}

func reply(c *esphomeapi.Client, url string) {
	c.Send(&esphomeapi.VoiceAssistantEventResponse{EventType: esphomeapi.VoiceEventTTSStart,
		Data: []esphomeapi.VoiceAssistantEventData{{Name: "text", Value: "Es ist sieben"}}})
	if url != "" {
		c.Send(&esphomeapi.VoiceAssistantEventResponse{EventType: esphomeapi.VoiceEventTTSEnd,
			Data: []esphomeapi.VoiceAssistantEventData{{Name: "url", Value: url}}})
	}
	c.Send(&esphomeapi.VoiceAssistantEventResponse{EventType: esphomeapi.VoiceEventRunEnd})
}

// finished: nächste Meldung "Ausgabe zu Ende" (innerhalb von d), mit der Zeit ihres Eintreffens.
func finished(t *testing.T, c *esphomeapi.Client, d time.Duration) (esphomeapi.VoiceAssistantAnnounceFinished, bool) {
	t.Helper()
	var m esphomeapi.VoiceAssistantAnnounceFinished
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		typ, b, err := c.Recv(time.Until(deadline))
		if err != nil {
			return m, false
		}
		if typ == msgAnnounceFinished {
			esphomeapi.Unmarshal(b, &m)
			return m, true
		}
	}
	return m, false
}

func jarvisSetup(t *testing.T) (*testApp, *esphomeSvc, *esphomeapi.Client) {
	ta, s := esphomeSetup(t, "cat "+micWithJarvis(t)+"; while :; do head -c 2048 /dev/zero; sleep 0.02; done")
	return ta, s, esphomeDial(t, s)
}

// Ende der Antwort: gemeldet, wenn sie zu Ende gespielt hat (nicht vorher); eine gescheiterte und eine angekündigte,
// aber nie geschickte Antwort enden ebenfalls (sonst bliebe der Satellit in Home Assistant auf "responding").
func TestESPHomeReplyFinished(t *testing.T) {
	srv := mediaServer(t)
	for _, tc := range []struct{ name, url string }{{"gespielt", "/antwort.flac"}, {"gescheitert", "/fehlt.flac"},
		{"ohne Ton", ""}} {
		t.Run(tc.name, func(t *testing.T) {
			ta, s, c := jarvisSetup(t)
			log := newPlayLog(t)
			s.tts.gstIn = log.cmd("reply", "0.6")
			heardQuestion(t, ta, c)
			url := ""
			if tc.url != "" {
				url = srv.URL + tc.url
			}
			reply(c, url)
			m, ok := finished(t, c, 5*time.Second)
			if !ok {
				t.Fatal("Ende der Antwort nicht gemeldet")
			}
			played := log.String()
			if want := tc.name == "gespielt"; m.Success != want || (want && played != "reply-start reply-end") {
				t.Fatalf("Meldung %+v nach %q", m, played)
			}
			if _, again := finished(t, c, 800*time.Millisecond); again {
				t.Fatal("Ende doppelt gemeldet")
			}
			if !waitFor(func() bool { return ta.voice.Status().State == "idle" }) {
				t.Fatalf("danach: %+v", ta.voice.Status())
			}
		})
	}
}

// Durchsage während der Antwort: wartet (samt Gong) bis zum Ende der Antwort; eine einzige Meldung, wenn alles
// gespielt hat (Home Assistant wartet auf genau eine).
func TestESPHomeAnnounceWaitsForReply(t *testing.T) {
	srv := mediaServer(t)
	ta, s, c := jarvisSetup(t)
	log := newPlayLog(t)
	s.tts.gstIn = log.cmd("reply", "0.8")
	ta.ann.pl.gstIn = log.cmd("ann", "0.2")
	heardQuestion(t, ta, c)
	reply(c, srv.URL+"/antwort.flac")
	if !waitFor(func() bool { return strings.HasPrefix(log.String(), "reply-start") }) {
		t.Fatal("Antwort spielt nicht")
	}
	c.Send(&esphomeapi.VoiceAssistantAnnounceRequest{MediaID: srv.URL + "/text.flac", Text: "Essen ist fertig",
		PreannounceMediaID: srv.URL + "/gong.flac"})
	m, ok := finished(t, c, 8*time.Second)
	if !ok || !m.Success {
		t.Fatalf("Meldung %+v (%v), gespielt: %q", m, ok, log.String())
	}
	if got := log.String(); got != "reply-start reply-end ann-start ann-end ann-start ann-end" {
		t.Fatalf("Reihenfolge: %q", got)
	}
	if _, again := finished(t, c, 800*time.Millisecond); again {
		t.Fatal("zweite Meldung")
	}
	if !waitFor(func() bool { return ta.voice.Status().State == "idle" }) {
		t.Fatalf("danach: %+v", ta.voice.Status())
	}
}

// Aktivierungswort während einer Durchsage: Sie endet (gemeldet, bevor die neue Anfrage startet), dann hört der
// Lautsprecher zu.
func TestWakeWordInterruptsAnnouncement(t *testing.T) {
	srv := mediaServer(t)
	ta, s := esphomeSetup(t, "sleep 1.5; cat "+micWithJarvis(t)+"; while :; do head -c 2048 /dev/zero; sleep 0.02; done")
	c := esphomeDial(t, s)
	log := newPlayLog(t)
	ta.ann.pl.gstIn = log.cmd("ann", "20")
	c.Send(&esphomeapi.SubscribeVoiceAssistantRequest{Subscribe: true, Flags: esphomeapi.VoiceSubscribeAPIAudio})
	c.Send(&esphomeapi.VoiceAssistantAnnounceRequest{MediaID: srv.URL + "/lang.flac", Text: "lange Durchsage"})
	m, ok := finished(t, c, 8*time.Second)
	if !ok || m.Success {
		t.Fatalf("Meldung %+v (%v)", m, ok)
	}
	if req := awaitRequest(t, c); !req.Start {
		t.Fatalf("Anfrage %+v", req)
	}
	if k, _, _, _ := ta.ann.pl.Info(); k != "" || strings.Contains(log.String(), "ann-end") {
		t.Fatalf("Durchsage läuft weiter (%q, %q)", k, log.String())
	}
}

// Aktivierungswort, während ein Timer klingelt: stoppt ihn und hört nicht zu (wie ESPHome-Sprachgeräte).
func TestWakeWordStopsRingingTimer(t *testing.T) {
	ta, s := esphomeSetup(t, "sleep 1.5; cat "+micWithJarvis(t)+"; while :; do head -c 2048 /dev/zero; sleep 0.02; done")
	c := esphomeDial(t, s)
	c.Send(&esphomeapi.SubscribeVoiceAssistantRequest{Subscribe: true, Flags: esphomeapi.VoiceSubscribeAPIAudio})
	ta.sch.fireTimer(Timer{ID: "t1", Name: "Tee"})
	if k, _, _, _ := ta.pl.Info(); k != "timer" {
		t.Fatalf("Timer klingelt nicht (%q)", k)
	}
	if !waitFor(func() bool { k, _, _, _ := ta.pl.Info(); return k == "" }) {
		t.Fatal("Timer klingelt weiter")
	}
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if typ, _, err := c.Recv(time.Until(deadline)); err == nil && typ == 90 {
			t.Fatal("hört nach dem Stoppen zu")
		}
	}
}
