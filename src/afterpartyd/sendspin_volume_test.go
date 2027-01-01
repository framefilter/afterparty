package main

import (
	"bufio"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSendspin: sendspin-cli mit --external-volume, so wie status-kv ihn zeigt; player-vol/player-mute setzen den
// Pegel als "local" (wie das Programm), server() wie ein Befehl des Servers.
type fakeSendspin struct {
	mu   sync.Mutex
	st   ssStatus
	sent []string
}

func (f *fakeSendspin) query() (ssStatus, error) { f.mu.Lock(); defer f.mu.Unlock(); return f.st, nil }
func (f *fakeSendspin) send(cmd string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, cmd)
	switch {
	case strings.HasPrefix(cmd, "player-vol "):
		f.st.vol, _ = strconv.Atoi(strings.TrimPrefix(cmd, "player-vol "))
	case cmd == "player-mute on", cmd == "player-mute off":
		f.st.muted = cmd == "player-mute on"
	}
	f.st.src = "local"
	return nil
}
func (f *fakeSendspin) server(vol int, muted bool) {
	f.mu.Lock()
	f.st = ssStatus{ssLevel{vol, muted}, "server", f.st.external, nil, f.st.young, f.st.online}
	f.mu.Unlock()
}
func (f *fakeSendspin) commands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...)
}

// slowVol: Gerät, das einen Befehl erst meldet, wenn land() es sagt (audio-ui antwortet über WAMP verzögert).
type slowVol struct {
	fakeVol
	pending *int
}

func (s *slowVol) SetVolume(v int) error { s.mu.Lock(); s.pending = &v; s.mu.Unlock(); return nil }
func (s *slowVol) land() {
	s.mu.Lock()
	if s.pending != nil {
		s.vol, s.pending = *s.pending, nil
	}
	s.mu.Unlock()
}

func ssSetup(t *testing.T, dev audioCtl, st ssStatus) (*ssVolume, *fakeSendspin, *time.Time) {
	t.Helper()
	ta := newTestApp(t, "2026-12-20 20:00:00")
	ta.app.vol = dev
	f := &fakeSendspin{st: st}
	now := time.Date(2026, 12, 20, 20, 0, 0, 0, time.UTC)
	b := &ssVolume{a: ta.app, query: f.query, send: f.send, now: func() time.Time { return now }}
	return b, f, &now
}

// Drehrad am Gerät: die neue Lautstärke geht an den Server (über sendspin-cli), nicht an dessen Verstärkung.
func TestSendspinVolumeKnobToServer(t *testing.T) {
	dev := &fakeVol{vol: 37}
	b, f, _ := ssSetup(t, dev, ssStatus{ssLevel{37, false}, "local", true, nil, false, false})
	b.tick()
	if c := f.commands(); len(c) != 0 {
		t.Fatalf("im Gleichstand gesendet: %v", c)
	}
	dev.SetVolume(45)
	b.tick()
	if c := f.commands(); len(c) != 1 || c[0] != "player-vol 45" {
		t.Fatalf("Drehrad: %v", c)
	}
	dev.SetMute(true)
	b.tick()
	if c := f.commands(); len(c) != 2 || c[1] != "player-mute on" {
		t.Fatalf("Stumm am Gerät: %v", c)
	}
}

// Music Assistant setzt Lautstärke und Stumm: das Gerät übernimmt beides; solange das Gerät den neuen Wert noch nicht
// meldet, geht der alte nicht zurück an den Server (sonst kämpften beide Seiten).
func TestSendspinVolumeServerToSpeaker(t *testing.T) {
	dev := &slowVol{fakeVol: fakeVol{vol: 37}}
	b, f, now := ssSetup(t, dev, ssStatus{ssLevel{37, false}, "local", true, nil, false, false})
	b.tick()
	f.server(30, false)
	b.tick()
	if dev.pending == nil || *dev.pending != 30 {
		t.Fatalf("Gerät nicht auf 30 gestellt")
	}
	*now = now.Add(500 * time.Millisecond)
	b.tick()
	if c := f.commands(); len(c) != 0 {
		t.Fatalf("alter Wert zurück an den Server: %v", c)
	}
	dev.land()
	b.tick()
	if c := f.commands(); len(c) != 0 || dev.level() != 30 {
		t.Fatalf("nach dem Übernehmen: %v, Gerät %d", c, dev.level())
	}
	f.server(30, true)
	b.tick()
	if _, m, _ := dev.Get(); !m {
		t.Fatal("Stumm vom Server nicht übernommen")
	}
}

// Nach einem Neustart von sendspin-cli (gemerkter oder voreingestellter Wert): das Gerät gibt den Wert vor.
func TestSendspinVolumeDeviceWinsAfterRestart(t *testing.T) {
	dev := &fakeVol{vol: 37}
	b, f, _ := ssSetup(t, dev, ssStatus{ssLevel{100, false}, "restored", true, nil, false, false})
	b.tick()
	if c := f.commands(); len(c) != 1 || c[0] != "player-vol 37" || dev.level() != 37 {
		t.Fatalf("Neustart: %v, Gerät %d", c, dev.level())
	}
}

// Vorgabe an; aus mit SENDSPIN_VOLUME="own" oder ohne den Dienst (wie services/sendspin.sh).
func TestSendspinVolumeEnabled(t *testing.T) {
	for _, tc := range []struct {
		cfg map[string]string
		on  bool
	}{
		{nil, true},
		{map[string]string{"SENDSPIN_SERVER": "ma:8927"}, true},
		{map[string]string{"SENDSPIN_VOLUME": "own"}, false},
		{map[string]string{"SERVICE_SENDSPIN": "off"}, false},
	} {
		ta := newTestApp(t, "2026-12-20 20:00:00")
		ta.cfg.Set(tc.cfg)
		if b := (&ssVolume{a: ta.app}); b.enabled() != tc.on {
			t.Errorf("%v: %v", tc.cfg, !tc.on)
		}
	}
}

// Music Assistant schickt zum Stumm Lautstärke 0: nach dem Aufheben gilt der Pegel von vorher, nicht 0.
func TestSendspinVolumeServerMuteKeepsLevel(t *testing.T) {
	ta := newTestApp(t, "2026-12-20 20:00:00")
	ta.vol.SetVolume(47)
	f := &fakeSendspin{st: ssStatus{ssLevel{47, false}, "local", true, nil, false, false}}
	b := &ssVolume{a: ta.app, query: f.query, send: f.send, now: time.Now}
	b.tick()
	f.server(0, true)
	b.tick()
	b.tick()
	if v, m, _ := ta.vol.Get(); v != 47 || !m {
		t.Fatalf("Gerät %d, stumm %v", v, m)
	}
	f.mu.Lock()
	f.st.muted, f.st.src = false, "server"
	f.mu.Unlock()
	b.tick()
	b.tick()
	if v, m, _ := ta.vol.Get(); v != 47 || m {
		t.Fatalf("aufgehoben: Gerät %d, stumm %v", v, m)
	}
}

// Steuer-Socket: eine Zeile je Verbindung, Antwort "ok" und key=value bis zum Ende.
func TestSendspinCtlSocket(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "c.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	got := make(chan string, 2)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(c).ReadString('\n')
			got <- line
			if line == "status-kv\n" {
				c.Write([]byte("ok\nversion=1\nplayer_volume=42\nplayer_muted=1\nplayer_volume_source=server\n" +
					"player_volume_external=1\n"))
			} else {
				c.Write([]byte("ok\n"))
			}
			c.Close()
		}
	}()
	st, err := ssQuery(sock)
	if err != nil || st.vol != 42 || !st.muted || st.src != "server" || !st.external {
		t.Fatalf("status-kv: %+v %v", st, err)
	}
	if err := ssSend(sock, "player-vol 37"); err != nil {
		t.Fatal(err)
	}
	<-got
	if l := <-got; l != "player-vol 37\n" {
		t.Fatalf("gesendet: %q", l)
	}
}

// muteZeroVol: wie das Gerät (audio-ui): stumm meldet es Lautstärke 0, nach dem Aufheben wieder den alten Wert.
type muteZeroVol struct{ fakeVol }

func (z *muteZeroVol) Get() (int, bool, bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.muted {
		return 0, true, true
	}
	return z.vol, false, true
}

// Stumm ist kein Pegel: die 0, die das Gerät stumm meldet, geht nie als Lautstärke an den Server und nie zurück ans
// Gerät; nach dem Aufheben (am Gerät, vom Server, nach einem Neustart) gilt wieder der Pegel von vorher.
func TestSendspinVolumeMuteIsNotZero(t *testing.T) {
	dev := &muteZeroVol{fakeVol{vol: 37}}
	b, f, _ := ssSetup(t, dev, ssStatus{ssLevel{37, false}, "local", true, nil, false, false})
	b.tick()
	dev.SetMute(true) // Home Assistant schaltet stumm
	b.tick()
	if c := f.commands(); len(c) != 1 || c[0] != "player-mute on" {
		t.Fatalf("Stumm am Gerät: %v", c)
	}
	dev.SetMute(false)
	b.tick()
	if c := f.commands(); len(c) != 2 || c[1] != "player-mute off" || dev.level() != 37 {
		t.Fatalf("Aufheben am Gerät: %v, Gerät %d", c, dev.level())
	}
	f.server(37, true) // Music Assistant schaltet stumm und hebt auf
	b.tick()
	b.tick()
	f.server(37, false)
	b.tick()
	b.tick()
	if v, m, _ := dev.Get(); v != 37 || m || len(dev.sets) != 0 {
		t.Fatalf("über den Server: Gerät %d stumm %v, gesetzt %v", v, m, dev.sets)
	}
	for _, c := range f.commands() {
		if c == "player-vol 0" {
			t.Fatalf("0 als Pegel gemeldet: %v", f.commands())
		}
	}
	// stumm, afterpartyd und sendspin-cli neu gestartet (Pegel unbekannt): nur Stumm abgleichen
	dev.SetMute(true)
	b2, f2, _ := ssSetup(t, dev, ssStatus{ssLevel{37, true}, "restored", true, nil, false, false})
	b2.tick()
	dev.SetMute(false)
	b2.tick()
	if c := f2.commands(); len(c) != 1 || c[0] != "player-mute off" || dev.level() != 37 || len(dev.sets) != 0 {
		t.Fatalf("nach Neustart: %v, Gerät %d, gesetzt %v", c, dev.level(), dev.sets)
	}
}

// sendspin-cli ohne --external-volume (die Einstellung ist gesetzt, der Dienst aber noch nicht neu gestartet): sein
// Pegel ist eine Verstärkung. Dann nichts abgleichen, sonst dämpfte er zusätzlich zum Gerät.
func TestSendspinVolumeOnlyWithAnExternalPlayer(t *testing.T) {
	dev := &fakeVol{vol: 37}
	b, f, _ := ssSetup(t, dev, ssStatus{ssLevel{100, false}, "restored", false, nil, false, false})
	b.tick()
	dev.SetVolume(45)
	b.tick()
	f.server(30, true)
	b.tick()
	if c := f.commands(); len(c) != 0 || dev.level() != 45 {
		t.Fatalf("ohne --external-volume abgeglichen: %v, Gerät %d", c, dev.level())
	}
}

// Das Gerät meldet beim Stummschalten erst Lautstärke 0, dann Stumm (zwei Ereignisse von audio-ui), beim Aufheben
// umgekehrt; dazwischen sieht der Abgleich eine nicht stumme 0. Die darf nicht als Pegel an den Server gehen (Music
// Assistant hob sonst mit Lautstärke 0 auf). Eine 0, die bleibt (Drehrad ganz zu), gilt nach kurzer Zeit.
func TestSendspinVolumeZeroBeforeMuteIsNotALevel(t *testing.T) {
	dev := &fakeVol{vol: 33}
	b, f, now := ssSetup(t, dev, ssStatus{ssLevel{33, false}, "local", true, nil, false, false})
	b.tick()
	dev.SetVolume(0) // erstes Ereignis: Lautstärke 0
	b.tick()
	*now = now.Add(500 * time.Millisecond)
	dev.SetMute(true) // zweites Ereignis: stumm (stumm meldet das Gerät weiter 0)
	b.tick()
	for _, c := range f.commands() {
		if c == "player-vol 0" {
			t.Fatalf("0 vor dem Stummschalten als Pegel gemeldet: %v", f.commands())
		}
	}
	if c := f.commands(); len(c) != 1 || c[0] != "player-mute on" {
		t.Fatalf("Stumm: %v", c)
	}
	dev.SetVolume(33) // Aufheben: erst wieder 33, dann nicht stumm
	dev.SetMute(false)
	b.tick()
	if c := f.commands(); len(c) != 2 || c[1] != "player-mute off" {
		t.Fatalf("Aufheben: %v", c)
	}
	dev.SetVolume(0) // Drehrad ganz zu, bleibt
	b.tick()
	*now = now.Add(2 * time.Second)
	b.tick()
	if c := f.commands(); len(c) != 3 || c[2] != "player-vol 0" {
		t.Fatalf("echte 0: %v", c)
	}
}

// Das Gerät bleibt bei einem anderen Pegel als dem vom Server (Grenze, Drehrad gleich danach): Der Server erfährt ihn.
func TestSendspinVolumeDeviceHasTheLastWord(t *testing.T) {
	ta := newTestApp(t, "2026-12-20 20:00:00")
	ta.vol.SetVolume(47)
	now := time.Now()
	f := &fakeSendspin{st: ssStatus{ssLevel{47, false}, "local", true, nil, false, false}}
	b := &ssVolume{a: ta.app, query: f.query, send: f.send, now: func() time.Time { return now }}
	b.tick()
	f.server(60, false)
	b.tick()
	ta.vol.SetVolume(50) // die Grenze
	b.tick()
	if len(f.commands()) != 0 {
		t.Fatalf("zu früh gemeldet: %v", f.commands())
	}
	now = now.Add(ssWait + time.Second)
	b.tick()
	if st, _ := f.query(); st.vol != 50 {
		t.Fatalf("Server zeigt %d, Gerät 50", st.vol)
	}
}

// Regler in Bewegung: der letzte Wert gilt, auch wenn das Gerät den vorigen noch nicht gemeldet hat.
func TestSendspinVolumeSliderMoves(t *testing.T) {
	ta := newTestApp(t, "2026-12-20 20:00:00")
	dev := &slowVol{}
	dev.vol = 47
	ta.app.vol = dev
	f := &fakeSendspin{st: ssStatus{ssLevel{47, false}, "local", true, nil, false, false}}
	b := &ssVolume{a: ta.app, query: f.query, send: f.send, now: time.Now}
	b.tick()
	for _, v := range []int{40, 33, 25} {
		f.server(v, false)
		b.tick()
	}
	dev.land()
	b.tick()
	if v := dev.level(); v != 25 || len(f.commands()) != 0 {
		t.Fatalf("Gerät %d, zurück gemeldet %v", v, f.commands())
	}
}

// Neustart von afterpartyd: ein alter Wert des Servers stellt das Drehrad nicht zurück.
func TestSendspinVolumeOldServerValueLoses(t *testing.T) {
	ta := newTestApp(t, "2026-12-20 20:00:00")
	ta.vol.SetVolume(20)
	f := &fakeSendspin{st: ssStatus{ssLevel{60, false}, "server", true, nil, false, false}}
	b := &ssVolume{a: ta.app, query: f.query, send: f.send, now: time.Now}
	b.tick()
	if st, _ := f.query(); ta.vol.level() != 20 || st.vol != 20 {
		t.Fatalf("Gerät %d, Server %d", ta.vol.level(), st.vol)
	}
}

// Music Assistant schickt beim Beginn den Pegel eines anderen Protokolls (DLNA: 100): der Lautsprecher bleibt leise und
// meldet seinen. Spielt die Musik, gilt der Regler; über die Grenze geht es auch kurz nicht.
func TestSendspinVolumeNoJumpAtStart(t *testing.T) {
	ta := newTestApp(t, "2026-12-20 20:00:00")
	ta.vol.SetVolume(15)
	f := &fakeSendspin{st: ssStatus{ssLevel{15, false}, "local", true, nil, false, false}}
	b := &ssVolume{a: ta.app, query: f.query, send: f.send, now: time.Now}
	b.tick()
	want := func(when string, v int) {
		t.Helper()
		b.tick()
		b.tick()
		if st, _ := f.query(); ta.vol.level() != v || st.vol != v {
			t.Fatalf("%s: Gerät %d, Server %d, erwartet %d", when, ta.vol.level(), st.vol, v)
		}
	}
	f.server(100, false)
	want("vor dem Anfang", 15)
	f.server(45, false)
	want("von 15 auf 45 vor dem Anfang", 15)
	f.server(35, false)
	want("mäßig vor dem Anfang", 35)
	ta.src.Update("sendspin", "playing", nil)
	f.server(90, false)
	want("gerade begonnen", 35)
	ta.at("2026-12-20 20:00:10")
	f.server(90, false)
	want("spielt", 90)
	ta.vol.SetVolume(15)
	want("Drehrad", 15)
	f.st.young = true // Stopp und gleich ein neuer Anfang: für den Hub spielt es noch
	f.server(100, false)
	want("schnell neu begonnen", 15)
	f.st.young = false
	ta.st.Update(func(s *Settings) { s.Sources.Max = 95 })
	ta.vol.sets = nil
	f.server(100, false)
	want("Grenze", 95)
	for _, v := range ta.vol.sets {
		if v > 95 {
			t.Fatalf("kurz über der Grenze: %v", ta.vol.sets)
		}
	}
}

// Nur Sendspin ist an: jeder Wert kommt vom Regler des Besitzers und gilt auch, solange nichts spielt.
func TestSendspinVolumeSliderWhileIdle(t *testing.T) {
	ta := newTestApp(t, "2026-12-20 20:00:00")
	off := map[string]string{"SERVICE_UPNP": "off", "SERVICE_AIRPLAY": "off", "SERVICE_CAST": "off"}
	for _, on := range []string{"", "SERVICE_UPNP", "SERVICE_AIRPLAY", "SERVICE_CAST"} {
		ta.cfg.Set(off)
		want := 96
		if on != "" {
			ta.cfg.Set(map[string]string{on: "on"})
			want = 32
		}
		ta.vol.SetVolume(32)
		f := &fakeSendspin{st: ssStatus{ssLevel{32, false}, "local", true, nil, false, false}}
		b := &ssVolume{a: ta.app, query: f.query, send: f.send, now: time.Now}
		b.tick()
		f.server(96, false)
		b.tick()
		b.tick()
		if st, _ := f.query(); ta.vol.level() != want || st.vol != want {
			t.Errorf("an: %q: Gerät %d, Server %d, erwartet %d", on, ta.vol.level(), st.vol, want)
		}
	}
}

// Gerade ausgeschaltet: Music Assistant kennt DLNA noch und kann dessen 100 schicken.
func TestGuardStaysAfterSwitchingOff(t *testing.T) {
	ta := newTestApp(t, "2026-12-20 20:00:00")
	ta.cfg.Set(map[string]string{"SERVICE_UPNP": "on", "SERVICE_AIRPLAY": "off", "SERVICE_CAST": "off"})
	ta.src.otherProtocols() // Run fragt alle 5 s
	ta.cfg.Set(map[string]string{"SERVICE_UPNP": "off"})
	for at, want := range map[string]bool{"2026-12-20 20:01:30": true, "2026-12-20 20:10:01": false} {
		ta.at(at)
		if got := ta.src.tooLoudAtStart("sendspin", 15, 100, false); got != want {
			t.Errorf("%s: abgelehnt %v, erwartet %v", at, got, want)
		}
	}
}

// Music Assistant senkt für eine Durchsage und stellt zurück, solange nichts spielt: der alte Pegel gilt wieder.
func TestSendspinVolumeBackToOwnLevel(t *testing.T) {
	ta := newTestApp(t, "2026-12-20 20:00:00")
	ta.vol.SetVolume(60)
	f := &fakeSendspin{st: ssStatus{ssLevel{60, false}, "local", true, nil, false, false}}
	b := &ssVolume{a: ta.app, query: f.query, send: f.send, now: time.Now}
	b.tick()
	for _, c := range [][2]int{{20, 20}, {60, 60}, {10, 10}, {100, 10}} {
		f.server(c[0], false)
		b.tick()
		b.tick()
		if ta.vol.level() != c[1] {
			t.Fatalf("Server %d: Gerät %d, erwartet %d", c[0], ta.vol.level(), c[1])
		}
	}
	if ta.src.tooLoudAtStart("sendspin", 5, 45, false) != true {
		t.Fatal("von 5 auf 45 beim Beginn")
	}
}
