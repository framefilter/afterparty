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
	say("afterpartyd", `2026/10/05 07:00:00 Timer "surprise for \"Mika\"" finished`)
	if m := nextLog(t, c); m.Message != "afterpartyd: Timer "+removed+" finished" {
		t.Errorf("%q", m.Message)
	}
}

// A long line full of addresses, as someone in the network could cause it: cut, and what was sent stays clean.
func TestESPHomeLogsLongLine(t *testing.T) {
	_, c, say, ask := logSpeaker(t)
	ask(4)
	var b strings.Builder
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&b, "02:00:00:00:%02x:%02x ", i/256, i%256)
	}
	say("x", b.String())
	if m := nextLog(t, c); len(m.Message) > espLogLine+3 || strings.Contains(m.Message, "02:00") {
		t.Fatalf("%d bytes: %.80q", len(m.Message), m.Message)
	}
}

func TestESPHomeLogLevel(t *testing.T) {
	for line, want := range map[string]uint32{
		"Watchdog: on, restarts the speaker 85 s after it stops being fed":                                                 espLogInfo,
		"Update confirmed (10 minutes without failure)":                                                                    espLogInfo,
		"Service sendspin keeps dying (3 x): next attempt in 60 s":                                                         espLogWarn,
		"Service afterpartyd: no scheduler tick for 90 s - stopping it":                                                    espLogWarn,
		"Watchdog: 3 starts without stable uptime - off until it has run":                                                  espLogWarn,
		"Sync #1: rtt=2100μs, error=644μs":                                                                                 espLogInfo,
		"bluetoothd[12]: src/adapter.c:reset_adv_monitors_complete() Failed to reset Adv Monitors: Unknown Command (0x01)": espLogInfo,
		"bluetoothd[12]: Failed to load LTKs for hci0: Timeout (0x08)":                                                     espLogInfo,
		"bluetoothd[12]: hci0 Load Connection Parameters failed: Unknown Command (0x01)":                                   espLogInfo,
		"bluetoothd[12]: Failed to set mode: Rejected (0x0b)":                                                              espLogWarn,
		"http: TLS handshake error from 192.0.2.7:5: remote error: tls: bad certificate":                                   espLogInfo,
		"arecord: pcm_read:2178: read error: Interrupted system call":                                                      espLogInfo,
		"[2026-10-05T07:00:00Z WARN  libmdns::fsm] dropping truncated packet from 192.0.2.7:5":                             espLogInfo,
		"Voice assistant: Home Assistant: speech-to-text failed (stt-stream-failed)":                                       espLogWarn,
		"Sendspin: error after Sync #3":                                                                                    espLogWarn,
		"[2026-10-05T07:00:00Z ERROR librespot] broken":                                                                    espLogError,
	} {
		if got := espLogLevel(line); got != want {
			t.Errorf("%q: level %d, want %d", line, got, want)
		}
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

// What the kernel said before Home Assistant was back comes along once, not at every connection.
func TestESPHomeLogsEarlierKernel(t *testing.T) {
	_, c, say, ask := logSpeaker(t)
	say("hook", "2026-12-31 10:00:00 ERROR: old")
	say(kernelService, "2026/12/31 10:00:01 Killed process x (up 5 s)")
	c.Send(&esphomeapi.SubscribeLogsRequest{Level: 2})
	if m := nextLog(t, c); m.Level != espLogWarn || m.Message != "kernel: Killed process x (up 5 s)" {
		t.Fatalf("%+v", m)
	}
	ask(0)
	ask(2)
	say("hook", "2026-12-31 10:00:02 ERROR: new")
	if m := nextLog(t, c); m.Message != "hook: ERROR: new" {
		t.Fatalf("%+v", m)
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
