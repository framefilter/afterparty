package main

import (
	"bufio"
	"errors"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSnapVolumeLinked(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	ta.vol.SetVolume(20)
	s := newSnapVolume(ta.app)
	var got []ssLevel
	s.rpc = func(l ssLevel) error { got = append(got, l); return nil }
	ev := func(vol, mute string) { s.event([]string{"--volume", vol, "--mute", mute}); s.tick(); s.tick() }
	want := func(when string, v int, server ssLevel) {
		t.Helper()
		if ta.vol.level() != v || s.level != server {
			t.Fatalf("%s: Gerät %d, Server %+v (%v)", when, ta.vol.level(), s.level, got)
		}
	}
	s.tick()
	if len(got) != 0 {
		t.Fatal("ohne Snapcast etwas gesendet")
	}
	ev("1", "false") // Beginn: der Server steht auf 100
	want("Beginn", 20, ssLevel{20, false})
	ev("0.35", "false")
	want("Regler", 35, ssLevel{35, false})
	ta.vol.SetVolume(28) // Drehrad
	s.tick()
	want("Drehrad", 28, ssLevel{28, false})
	ta.src.Update("snapcast", "playing", nil)
	ta.at("2026-10-01 20:00:10")
	ev("1", "false") // Server ohne Gedächtnis neu gestartet
	want("Sprung auf 100", 28, ssLevel{28, false})
	ta.cfg.Set(map[string]string{"SERVICE_UPNP": "off", "SERVICE_AIRPLAY": "off", "SERVICE_CAST": "off"})
	ta.src.otherSeen = time.Time{}
	ev("1", "false")
	want("Sprung auf 100, sonst alles aus", 28, ssLevel{28, false})
	ev("0.7", "false")
	want("Regler beim Spielen", 70, ssLevel{70, false})
	ev("0.7", "true")
	if _, m, _ := ta.vol.Get(); !m {
		t.Fatal("Stumm nicht übernommen")
	}
	s.event([]string{"--volume", "nan", "--mute", "false"})
	s.event([]string{"--volume", "7", "--mute", "false"})
	want("Unsinn", 70, ssLevel{70, true})
}

// Der Steuer-Port antwortet nicht: das Gerät folgt dem Regler schrittweise.
func TestSnapVolumeUnlinked(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	ta.vol.SetVolume(20)
	s := newSnapVolume(ta.app)
	s.rpc = func(ssLevel) error { return errors.New("zu") }
	for _, c := range []struct {
		vol  string
		want int
	}{{"1", 20}, {"0.9", 18}, {"0.95", 28}, {"0.7", 20}, {"1", 20}} {
		s.event([]string{"--volume", c.vol, "--mute", "false"})
		s.tick()
		if ta.vol.level() != c.want {
			t.Fatalf("%s: %d, erwartet %d", c.vol, ta.vol.level(), c.want)
		}
	}
}

// afterpartyd neu gestartet, snapclient nicht: er meldet nichts von selbst, das Drehrad zählt trotzdem.
func TestSnapVolumeAfterRestart(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	s := newSnapVolume(ta.app)
	s.rpc = func(ssLevel) error { return nil }
	s.on = true
	s.tick()
	ta.vol.SetVolume(35)
	s.tick()
	if s.level.vol != 35 {
		t.Fatalf("Drehrad nicht gemeldet: %+v", s.level)
	}
	s.event([]string{"--volume", "0.5", "--mute", "false"})
	s.tick()
	if ta.vol.level() != 50 {
		t.Fatalf("erster Schritt des Reglers: %d", ta.vol.level())
	}
}

func TestSnapSetVolume(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	line := make(chan string, 1)
	answer := `{"id":1,"jsonrpc":"2.0","result":{}}`
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			l, _ := bufio.NewReader(c).ReadString('\n')
			c.Write([]byte(`{"jsonrpc":"2.0","method":"Server.OnUpdate"}` + "\r\n" + answer + "\r\n"))
			c.Close()
			line <- l
		}
	}()
	if err := snapSetVolume(ln.Addr().String(), "aabb", ssLevel{30, false}); err != nil {
		t.Fatal(err)
	}
	if l := <-line; !strings.Contains(l, `"id":"aabb"`) || !strings.Contains(l, `"percent":30`) {
		t.Fatal(l)
	}
	answer = `{"id":1,"jsonrpc":"2.0","error":{"code":-32603,"message":"Client not found"}}`
	if err := snapSetVolume(ln.Addr().String(), "aabb", ssLevel{30, false}); err == nil || err.Error() != "Client not found" {
		t.Fatal(err)
	}
}

// Gegen einen echten gmediarender: DLNA_TEST_URL=http://<adresse>:49494/upnp/control/rendercontrol1
func TestDlnaVolumeReal(t *testing.T) {
	u := os.Getenv("DLNA_TEST_URL")
	if u == "" {
		t.Skip("DLNA_TEST_URL nicht gesetzt")
	}
	ta := newTestApp(t, "2026-10-01 20:00:00")
	ta.vol.SetVolume(20)
	d, app := newDlnaVolume(ta.app), newDlnaVolume(ta.app) // app: der Regler eines anderen Programms
	d.url, app.url = func() string { return u }, func() string { return u }
	step := func(when string, v int, muted bool) {
		t.Helper()
		d.b.tick()
		d.b.tick()
		st, err := app.query()
		if _, m, _ := ta.vol.Get(); err != nil || ta.vol.level() != v || m != muted || st.ssLevel != (ssLevel{v, muted}) {
			t.Fatalf("%s: Gerät %d stumm %v, DLNA %+v %v", when, ta.vol.level(), m, st, err)
		}
	}
	set := func(cmd string) {
		t.Helper()
		if _, err := app.query(); err != nil {
			t.Fatal(err)
		}
		if err := app.send(cmd); err != nil {
			t.Fatal(err)
		}
	}
	step("Beginn", 20, false)
	set("player-vol 100")
	step("100 vor dem Anfang", 20, false)
	set("player-vol 38")
	step("Regler", 38, false)
	ta.vol.SetVolume(25)
	step("Drehrad", 25, false)
	set("player-mute on")
	step("stumm", 25, true)
	set("player-mute off")
	step("wieder laut", 25, false)
	ta.vol.SetVolume(0)
	d.b.tick()
	time.Sleep(ssZeroHold + 100*time.Millisecond)
	step("Null ist nicht stumm", 0, false)
}

// Was von hier kam, gilt beim Zurücklesen nicht als neuer Wunsch, auch wenn das Drehrad inzwischen weiter ist.
func TestPushedIsNotServer(t *testing.T) {
	var p pushed
	now := time.Now()
	is := func(v int, at time.Time, src string, level int) {
		t.Helper()
		if st := p.status(ssLevel{v, false}, at); st.src != src || st.vol != level {
			t.Fatalf("%d: %+v, erwartet %s %d", v, st, src, level)
		}
	}
	p.push(ssLevel{25, false}, now)
	p.push(ssLevel{30, false}, now)
	is(25, now, "local", 30) // verspätetes Echo
	is(30, now, "local", 30)
	is(25, now.Add(3*time.Second), "server", 25)
	is(30, now.Add(3*time.Second), "server", 30)
}

// Gegen einen echten snapserver: SNAP_TEST_ADDR=<adresse>:1705, Client-Kennung aabbccddeeff.
func TestSnapSetVolumeReal(t *testing.T) {
	addr := os.Getenv("SNAP_TEST_ADDR")
	if addr == "" {
		t.Skip("SNAP_TEST_ADDR nicht gesetzt")
	}
	if err := snapSetVolume(addr, "aabbccddeeff", ssLevel{37, true}); err != nil {
		t.Fatal(err)
	}
	if err := snapSetVolume(addr, "nobody", ssLevel{37, true}); err == nil {
		t.Fatal("unbekannter Client ohne Fehler")
	}
}
