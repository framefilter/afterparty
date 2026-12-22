package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"testing"
	"time"

	"afterparty/esphomeapi"
)

// nextRequest: nächste Anfrage des Lautsprechers (Ton dazwischen überspringen).
func nextRequest(t *testing.T, c *esphomeapi.Client, d time.Duration) esphomeapi.VoiceAssistantRequest {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		typ, b, err := c.Recv(time.Until(deadline))
		if err != nil {
			t.Fatalf("keine Anfrage: %v", err)
		}
		if typ == 90 {
			var req esphomeapi.VoiceAssistantRequest
			esphomeapi.Unmarshal(b, &req)
			return req
		}
	}
}

// Rückfrage (continue_conversation): Home Assistant wählt den Assistenten nur nach der Wortform; ohne sie ginge die
// Rückfrage an den ersten. Sie wiederholt also das Wort der Unterhaltung, frühestens 2 s nach dessen Anfrage (sonst
// verwirft Home Assistant sie als doppeltes Aufwachen).
func TestESPHomeFollowUpKeepsWakePhrase(t *testing.T) {
	_, s := esphomeSetup(t, "cat "+micWithJarvis(t)+"; while :; do head -c 2048 /dev/zero; sleep 0.02; done")
	s.tts.gstIn = func(string) *exec.Cmd { return exec.Command("sh", "-c", "cat >/dev/null; echo 'Got EOS'") }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "tts") }))
	defer srv.Close()
	c := esphomeDial(t, s)
	checkVoiceConfig(t, c)
	c.Send(&esphomeapi.SubscribeVoiceAssistantRequest{Subscribe: true, Flags: esphomeapi.VoiceSubscribeAPIAudio})
	first := awaitRequest(t, c)
	at := time.Now()
	if first.WakeWordPhrase != "Hey Jarvis" {
		t.Fatalf("erste Anfrage: %+v", first)
	}
	c.Send(&esphomeapi.VoiceAssistantResponse{})
	c.Send(&esphomeapi.VoiceAssistantEventResponse{EventType: esphomeapi.VoiceEventRunStart})
	c.Send(&esphomeapi.VoiceAssistantEventResponse{EventType: esphomeapi.VoiceEventSTTEnd,
		Data: []esphomeapi.VoiceAssistantEventData{{Name: "text", Value: "stell einen Timer"}}})
	c.Send(&esphomeapi.VoiceAssistantEventResponse{EventType: esphomeapi.VoiceEventIntentEnd,
		Data: []esphomeapi.VoiceAssistantEventData{{Name: "continue_conversation", Value: "1"}, {Name: "conversation_id", Value: "c1"}}})
	c.Send(&esphomeapi.VoiceAssistantEventResponse{EventType: esphomeapi.VoiceEventTTSEnd,
		Data: []esphomeapi.VoiceAssistantEventData{{Name: "url", Value: srv.URL + "/wie-lange.flac"}}})
	c.Send(&esphomeapi.VoiceAssistantEventResponse{EventType: esphomeapi.VoiceEventRunEnd})
	next := nextRequest(t, c, 8*time.Second)
	if !next.Start || next.WakeWordPhrase != "Hey Jarvis" || next.ConversationID != "c1" {
		t.Fatalf("Rückfrage: %+v", next)
	}
	if d := time.Since(at); d < 2*time.Second {
		t.Fatalf("Rückfrage %s nach der ersten Anfrage (Home Assistant: doppeltes Aufwachen)", d)
	}
}
