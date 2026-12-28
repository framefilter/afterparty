package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"afterparty/esphomeapi"
)

func nextLog(t *testing.T, c *esphomeapi.Client) esphomeapi.SubscribeLogsResponse {
	t.Helper()
	var m esphomeapi.SubscribeLogsResponse
	if err := esphomeapi.Unmarshal(expectMsg(t, c, 29), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// logSpeaker: a speaker with a log; say writes a line as a service does, ask subscribes and waits until it took effect.
func logSpeaker(t *testing.T) (s *esphomeSvc, c *esphomeapi.Client, say func(service, text string), ask func(level uint32)) {
	ta, s := esphomeSetup(t, "")
	ta.logs = newLogHub(nil)
	c = esphomeDial(t, s)
	say = func(service, text string) { ta.logs.publish(logLine{Time: time.Now(), Service: service, Text: text}) }
	ask = func(level uint32) {
		c.Send(&esphomeapi.SubscribeLogsRequest{Level: level})
		c.Send(&esphomeapi.PingRequest{}) // answered after the request before it
		expectMsg(t, c, 8)
	}
	return s, c, say, ask
}

func logListeners(s *esphomeSvc) int {
	s.a.logs.mu.Lock()
	defer s.a.logs.mu.Unlock()
	return len(s.a.logs.subs)
}

func TestESPHomeLogs(t *testing.T) {
	s, c, say, ask := logSpeaker(t)
	if logListeners(s) != 0 {
		t.Fatal("sent without being asked for")
	}
	ask(4) // the integration at level "info"
	say("hook", "2026-10-05 07:00:00 Update confirmed (10 minutes without failure)")
	if m := nextLog(t, c); m.Level != espLogInfo || m.Message != "hook: Update confirmed (10 minutes without failure)" {
		t.Fatalf("%+v", m)
	}
	say("hook", "2026-10-05 07:00:01 ERROR: sound x not mounted")
	if m := nextLog(t, c); m.Level != espLogError {
		t.Fatalf("%+v", m)
	}
	ask(espLogWarn) // Home Assistant's default
	say("afterpartyd", "2026/10/05 07:00:02 Radio: playing")
	say("afterpartyd", "2026/10/05 07:00:03 Radio: connection failed")
	if m := nextLog(t, c); m.Level != espLogWarn || m.Message != "afterpartyd: Radio: connection failed" {
		t.Fatalf("%+v", m)
	}
	ask(0)
	if !waitFor(func() bool { return logListeners(s) == 0 }) {
		t.Fatal("still sending after the option was turned off")
	}
	ask(4)
	c.Close()
	if !waitFor(func() bool { return logListeners(s) == 0 }) {
		t.Fatal("still sending after the end of the connection")
	}
}

func TestESPHomeLogsClean(t *testing.T) {
	s, c, say, ask := logSpeaker(t)
	s.a.wifiFn = func() wifiStatus { return wifiStatus{SSID: "Example & Net"} }
	ask(4)
	say("x", "password=hunter2 token: abcdef Example & Net 02:00:00:aa:bb:01 http://user:pw@radio.example.org/a?key=zzz SP:0"+strings.Repeat("A", 40)+" \x1b[31m\xff")
	m := nextLog(t, c)
	for _, w := range []string{"hunter2", "abcdef", "Example & Net", "00:00:aa", "user:pw", "zzz", "SP:0A", "\x1b", "\xff"} {
		if strings.Contains(m.Message, w) {
			t.Errorf("%q in %q", w, m.Message)
		}
	}
	say("afterpartyd", "2026/10/05 07:00:00 Announcement: dinner is ready")
	if m := nextLog(t, c); strings.Contains(m.Message, "dinner") {
		t.Errorf("%q", m.Message)
	}
}

func TestESPHomeLogsLimit(t *testing.T) {
	_, c, say, ask := logSpeaker(t)
	ask(4)
	for i := 1; i <= espLogPerMin+20; i++ {
		say("x", fmt.Sprint("line ", i))
		if i > espLogPerMin+1 {
			continue
		}
		if m := nextLog(t, c); strings.HasPrefix(m.Message, "x: line") != (i <= espLogPerMin) {
			t.Fatalf("%d: %+v", i, m)
		}
	}
	c.Send(&esphomeapi.PingRequest{})
	for {
		typ, _, err := c.Recv(2 * time.Second)
		if err != nil || typ == 29 {
			t.Fatalf("message %d, %v", typ, err)
		}
		if typ == 8 {
			break
		}
	}
}

// Before a key is set nothing but pairing is answered, the log neither.
func TestESPHomeLogsNeedKey(t *testing.T) {
	start, _ := newSpeaker(t)
	s := start()
	s.a.logs = newLogHub(nil)
	c := dialESPHome(t, s, make([]byte, 32))
	c.Send(&esphomeapi.HelloRequest{ClientInfo: "test", APIVersionMajor: 1, APIVersionMinor: 10})
	c.Send(&esphomeapi.SubscribeLogsRequest{Level: 7})
	c.Send(&esphomeapi.PingRequest{})
	expectMsg(t, c, 8)
	if logListeners(s) != 0 {
		t.Fatal("log without a key")
	}
}
