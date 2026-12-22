package main

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"afterparty/esphomeapi"
)

// timerListState: Home Assistant meldet nach dem Abonnieren den Zustand seiner Timer-Liste dieses Geräts (Anzahl
// laufender Timer); der Lautsprecher abonniert sie selbst (SubscribeHomeAssistantStateResponse).
func timerListState(t *testing.T, c *esphomeapi.Client, n string) {
	t.Helper()
	c.Send(&esphomeapi.SubscribeHomeAssistantStatesRequest{})
	var sub esphomeapi.SubscribeHomeAssistantStateResponse
	esphomeapi.Unmarshal(expectMsg(t, c, 39), &sub)
	if sub.EntityID != "timer_list.kuche_sud_timers" {
		t.Fatalf("abonniert %q", sub.EntityID)
	}
	c.Send(&esphomeapi.HomeAssistantStateResponse{EntityID: sub.EntityID, State: n})
	time.Sleep(200 * time.Millisecond)
}

// logTap: Protokoll, das Goroutinen der Dienste schreiben, während der Test liest.
type logTap struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logTap) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logTap) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func (l *logTap) Reset() {
	l.mu.Lock()
	l.buf.Reset()
	l.mu.Unlock()
}

func voiceTimers(ta *testApp) map[string]Timer {
	out := map[string]Timer{}
	for _, tm := range ta.st.Snapshot().Timers {
		if tm.Voice != "" {
			out[tm.Voice] = tm
		}
	}
	return out
}

func startHATimer(c *esphomeapi.Client, id, name string, secs uint32) {
	c.Send(&esphomeapi.VoiceAssistantTimerEventResponse{EventType: esphomeapi.TimerStarted, TimerID: id, Name: name,
		TotalSeconds: secs, SecondsLeft: secs, IsActive: true})
}

// Während der Lautsprecher getrennt war, schickt Home Assistant keine Änderungen und beim Verbinden keine Liste
// (ESPHome-API); die abonnierte Timer-Liste verrät nur die Anzahl. Eine leere Liste kann ein Abbruch sein, aber auch ein
// Neustart oder Absturz von Home Assistant (die Liste liegt dort nur im Speicher); eine kürzere sagt nicht, welcher
// fehlt. Ein verpasster Timer wiegt schwerer als einer, der trotz Abbruch klingelt: nach einer Trennung bleibt jeder,
// jede Entscheidung steht im Protokoll. Herausgenommen wird ein Timer nur, wenn Home Assistant ihn abbricht.
func TestESPHomeTimersAfterReconnect(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	ta.cfg.Set(map[string]string{"DEVICE_NAME": "Küche Süd"})
	var buf logTap
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	c := esphomeDial(t, s)
	startHATimer(c, "t1", "Tee", 300)
	startHATimer(c, "t2", "Nudeln", 600)
	time.Sleep(200 * time.Millisecond)
	for i, step := range []struct{ n, logged string }{
		{"2", "still runs all 2"},
		{"1", "runs 1 of the speaker's 2"}, // nicht zu sagen, welcher fehlt
		{"0", "reports no running timers"}, // Absturz ohne Abmeldung, Neustart oder Abbruch
	} {
		c.Close()
		ta.at(fmt.Sprintf("2026-10-05 07:0%d:00", i+1))
		buf.Reset()
		c = esphomeDial(t, s)
		timerListState(t, c, step.n)
		if v := voiceTimers(ta); len(v) != 2 || !v["t1"].End.After(ta.clock()) {
			t.Fatalf("Liste %s: Timer herausgenommen: %+v", step.n, v)
		}
		if !strings.Contains(buf.String(), step.logged) {
			t.Fatalf("Liste %s: Entscheidung nicht im Protokoll: %q", step.n, buf.String())
		}
	}
	// ausdrücklich abgebrochen, während verbunden: klingelt nicht
	c.Send(&esphomeapi.VoiceAssistantTimerEventResponse{EventType: esphomeapi.TimerCancelled, TimerID: "t1"})
	time.Sleep(200 * time.Millisecond)
	if _, ok := voiceTimers(ta)["t1"]; ok {
		t.Fatal("abgebrochen, klingelt trotzdem")
	}
	// Home Assistant führt mehr, als der Lautsprecher kennt (während der Trennung gestellt): steht im Protokoll
	c.Close()
	ta.at("2026-10-05 07:05:00")
	buf.Reset()
	c = esphomeDial(t, s)
	timerListState(t, c, "3")
	if !strings.Contains(buf.String(), "2 timers the speaker does not know") {
		t.Fatalf("unbekannte Timer nicht im Protokoll: %q", buf.String())
	}
}

// Beendet Home Assistant einen Timer vorzeitig (finish), klingelt der Lautsprecher jetzt, nicht erst zu seiner Zeit.
func TestESPHomeTimerFinishedEarly(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	c := esphomeDial(t, s)
	startHATimer(c, "t1", "Tee", 300)
	time.Sleep(200 * time.Millisecond)
	c.Send(&esphomeapi.VoiceAssistantTimerEventResponse{EventType: esphomeapi.TimerFinished, TimerID: "t1", Name: "Tee",
		TotalSeconds: 300, SecondsLeft: 0})
	time.Sleep(200 * time.Millisecond)
	if tm, ok := voiceTimers(ta)["t1"]; ok && tm.End.After(ta.clock()) {
		t.Fatalf("klingelt erst um %s", tm.End)
	}
}

// Zu seiner Zeit meldet Home Assistant "fertig" oft einen Augenblick vor dem eigenen Ende: das ist kein vorzeitiges
// Ende (das Protokoll sagte sonst bei jedem Timer "finished early").
func TestESPHomeTimerFinishedOnTime(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	c := esphomeDial(t, s)
	startHATimer(c, "t1", "Tee", 60)
	time.Sleep(200 * time.Millisecond)
	var buf logTap
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	ta.at("2026-10-05 07:00:59")
	c.Send(&esphomeapi.VoiceAssistantTimerEventResponse{EventType: esphomeapi.TimerFinished, TimerID: "t1", Name: "Tee",
		TotalSeconds: 60, SecondsLeft: 0})
	time.Sleep(200 * time.Millisecond)
	if strings.Contains(buf.String(), "early") {
		t.Fatalf("pünktlich als vorzeitig gemeldet: %s", buf.String())
	}
	if tm, ok := voiceTimers(ta)["t1"]; ok && tm.End.After(ta.clock()) {
		t.Fatalf("klingelt erst um %s", tm.End)
	}
}
