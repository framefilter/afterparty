package main

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestPolicyLastMutesOthersAndReleases(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	ta.src.Update("sendspin", "playing", nil)
	ta.src.Update("spotify", "playing", map[string]string{"title": "Lied"})
	if !ta.mix.Muted("sendspin") || ta.mix.Muted("spotify") {
		t.Fatalf("stumm: %v", ta.mix.MutedList())
	}
	if ta.src.Active() != "spotify" {
		t.Fatalf("aktiv %q", ta.src.Active())
	}
	// Spotify endet: nach 5 s wird Sendspin wieder frei
	ta.src.Update("spotify", "paused", map[string]string{})
	ta.src.tick()
	if !ta.mix.Muted("sendspin") {
		t.Fatal("zu früh freigegeben")
	}
	ta.at("2026-10-01 20:00:06")
	ta.src.tick()
	if ta.mix.Muted("sendspin") {
		t.Fatal("nicht freigegeben")
	}
}

func TestPolicyStopsRadio(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	ta.pl.PlayURL("radio", "A", "http://a")
	ta.src.Update("radio", "playing", nil)
	ta.src.Update("airplay", "playing", nil)
	if k, _, _, _ := ta.pl.Info(); k == "radio" {
		t.Fatal("Radio läuft weiter")
	}
}

func TestPolicyMixKeepsAll(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	ta.st.Update(func(s *Settings) { s.Sources.Policy = "mix" })
	ta.src.Update("sendspin", "playing", nil)
	ta.src.Update("spotify", "playing", nil)
	if len(ta.mix.MutedList()) != 0 {
		t.Fatalf("mix schaltet stumm: %v", ta.mix.MutedList())
	}
}

func TestVolumeLimits(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	ta.st.Update(func(s *Settings) {
		s.Sources.Max = 80
		s.Sources.Limits = map[string]SourceLimit{"bluetooth": {Max: 50, Start: 25}}
	})
	ta.vol.SetVolume(90)
	ta.src.EnforceMax()
	if ta.vol.level() != 80 {
		t.Fatalf("Gesamtgrenze: %d", ta.vol.level())
	}
	ta.src.Update("bluetooth", "playing", nil)
	ta.src.EnforceMax()
	if ta.vol.level() != 50 && ta.vol.level() != 25 {
		t.Fatalf("Grenze Bluetooth: %d", ta.vol.level())
	}
}

func TestSpotifyEvents(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	ta.src.spotifyEvent(map[string]string{"PLAYER_EVENT": "session_connected"})
	ta.src.spotifyEvent(map[string]string{"PLAYER_EVENT": "volume_changed", "VOLUME": "65535"})
	if ta.vol.level() != 30 {
		t.Fatal("Lautstärke beim Verbinden übernommen")
	}
	ta.at("2026-10-01 20:00:05")
	ta.src.spotifyEvent(map[string]string{"PLAYER_EVENT": "volume_changed", "VOLUME": "32768"})
	if ta.vol.level() != 15 {
		t.Fatalf("Lautstärke %d", ta.vol.level())
	}
	ta.src.spotifyEvent(map[string]string{"PLAYER_EVENT": "playing"})
	ta.src.spotifyEvent(map[string]string{"PLAYER_EVENT": "track_changed", "NAME": "Song", "ARTISTS": "Daft Punk\nPharrell Williams", "ALBUM": "RAM"})
	l := ta.src.List()
	if len(l) != 1 || l[0].Title != "Song" || l[0].Artist != "Daft Punk, Pharrell Williams" || l[0].State != "playing" {
		t.Fatalf("%+v", l)
	}
}

func TestAirplayEvents(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	ta.src.airplayEvent([]string{"volume", "-15.00,0.00,-96.30,0.00"})
	if ta.vol.level() != 30 { // nur der Bezug
		t.Fatalf("erster Wert: %d %%", ta.vol.level())
	}
	ta.src.airplayEvent([]string{"volume", "-12.00,0.00,-96.30,0.00"})
	if ta.vol.level() != 44 {
		t.Fatalf("AirPlay -15 dB auf -12 dB -> %d %%", ta.vol.level())
	}
	if airplayPercent(-144) != 0 || airplayPercent(0) != 100 {
		t.Fatal("Grenzen")
	}
}

func TestAirplayMetaParse(t *testing.T) {
	in := "<item><type>636f7265</type><code>6d696e6d</code><length>4</length>\n<data encoding=\"base64\">\nU29uZw==</data></item>\n" +
		"<item><type>73736e63</type><code>70656e64</code><length>0</length></item>\n"
	var got []airplayItem
	parseAirplayMeta(bufio.NewReader(strings.NewReader(in)), func(it airplayItem) { got = append(got, it) })
	if len(got) != 2 || got[0].Type != "core" || got[0].Code != "minm" || string(got[0].Data) != "Song" || got[1].Code != "pend" {
		t.Fatalf("%+v", got)
	}
}

// Erkennung über offene Wiedergabegeräte: nachgebildetes /proc mit einem UPnP-Prozess.
func TestPCMDetection(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	dir := t.TempDir()
	oldSvc, oldRun := servicesDir, runDir
	servicesDir, runDir = filepath.Join(dir, "svc"), filepath.Join(dir, "run")
	t.Cleanup(func() { servicesDir, runDir = oldSvc, oldRun })
	os.MkdirAll(servicesDir, 0o755)
	os.MkdirAll(runDir, 0o755)
	os.WriteFile(filepath.Join(servicesDir, "gmrender.sh"), []byte("#!/bin/sh\n# title: UPnP\n# group: upnp\n# process: gmediarender\n"), 0o755)
	// Dienstskript-PID 4242 (exec), Kindprozess 4243 hat das Gerät offen
	os.WriteFile(filepath.Join(runDir, "afterparty-svc-gmrender.pid"), []byte("4242\n"), 0o644)
	proc := ta.src.procRoot
	os.MkdirAll(filepath.Join(proc, "4243", "fd"), 0o755)
	os.WriteFile(filepath.Join(proc, "4243", "stat"), []byte("4243 (gst) S "+strconv.Itoa(4242)+" 1 1"), 0o644)
	os.Symlink("/dev/snd/pcmC1D0p", filepath.Join(proc, "4243", "fd", "7"))
	if g := ta.src.pcmGroups(); !g["upnp"] {
		t.Fatalf("UPnP nicht erkannt: %v", g)
	}
}

func TestMixerSync(t *testing.T) {
	m := &fakeMixer{ctl: map[string]int{"system": 180, "Afterparty Music": 10, "Afterparty Announce": 0}}
	for _, s := range sourceNames {
		m.ctl["Quelle "+s] = 0
	}
	x := newMixSync(m)
	x.sync(true)
	if m.ctl["Afterparty Music"] != 180 || m.ctl["Quelle spotify"] != 255 || m.ctl["Afterparty Announce"] != 180 {
		t.Fatalf("%v", m.ctl)
	}
	x.SetMuted("spotify", true)
	x.Duck(15)
	x.sync(false)
	if m.ctl["Quelle spotify"] != 0 || m.ctl["Quelle radio"] != softvolForDB(15) {
		t.Fatalf("%v", m.ctl)
	}
	if softvolForDB(0) != 255 || softvolForDB(60) != 0 {
		t.Fatal("softvolForDB")
	}
}

func TestServiceHeadersAndGroups(t *testing.T) {
	dir := t.TempDir()
	servicesDir = filepath.Join(dir, "svc")
	t.Cleanup(func() { servicesDir = "/data/afterparty/services" })
	os.MkdirAll(servicesDir, 0o755)
	os.WriteFile(filepath.Join(servicesDir, "shairport.sh"), []byte("#!/bin/sh\n# title: AirPlay\n# group: airplay\n# process: shairport-sync\n# ports: tcp 5000\n# default: on\nexec x\n"), 0o755)
	os.WriteFile(filepath.Join(servicesDir, "snapclient.sh"), []byte("#!/bin/sh\n# title: Snapcast\n# group: snapcast\n# default: off\n"), 0o755)
	os.WriteFile(filepath.Join(servicesDir, "kaputt.sh"), []byte("#!/bin/sh\n"), 0o644) // nicht ausführbar: zählt nicht
	cfg := &shellConfig{path: filepath.Join(dir, "config")}
	cfg.Set(map[string]string{"AIRPLAY": "off"})
	defs := serviceDefs()
	if len(defs) != 2 || defs[0].Title != "AirPlay" || defs[0].Ports != "tcp 5000" {
		t.Fatalf("%+v", defs)
	}
	g := serviceGroups(cfg)
	if len(g) != 2 || g[0].Enabled || g[1].Enabled {
		t.Fatalf("alter Schalter AIRPLAY oder Vorgabe off nicht beachtet: %+v", g)
	}
	setGroup(cfg, "snapcast", true)
	setGroup(cfg, "airplay", true)
	if g := serviceGroups(cfg); !g[0].Enabled || !g[1].Enabled {
		t.Fatalf("%+v", g)
	}
	if setGroup(cfg, "gibtsnicht", true) == nil {
		t.Fatal("unbekannte Gruppe angenommen")
	}
}

// Der Regler der Spotify-App steht anders als das Gerät: kein Sprung, ganz unten ist 0, und gleich bleibt gleich.
func TestFollowSlider(t *testing.T) {
	for _, c := range [][4]int{{20, 100, 94, 18}, {20, 100, 50, 10}, {20, 50, 0, 0}, {10, 50, 100, 100}, {20, 50, 55, 28},
		{47, 47, 60, 60}, {47, 47, 30, 30}, {47, 99, 100, 49}, {20, 90, 95, 30}, {20, 94, 100, 32}, {33, 70, 70, 33}, {0, 0, 40, 40}} {
		if got := followSlider(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("Gerät %d, App %d -> %d: %d, erwartet %d", c[0], c[1], c[2], got, c[3])
		}
	}
	for dev := 0; dev <= 100; dev++ {
		for was := 0; was <= 100; was++ {
			for v := 0; v <= 100; v++ {
				got := followSlider(dev, was, v)
				if got < 0 || got > 100 || v < was && got > dev || v > was && got < dev || dev == was && got != v {
					t.Fatalf("Gerät %d, App %d -> %d: %d", dev, was, v, got)
				}
			}
		}
	}
}

func sendspinApp(t *testing.T, control error) (*testApp, *[]string) {
	ta := newTestApp(t, "2026-10-01 22:00:00")
	old, sent := sendspinControl, &[]string{}
	sendspinControl = func(c string) error { *sent = append(*sent, c); return control }
	t.Cleanup(func() { sendspinControl = old })
	ta.src.Update("sendspin", "playing", nil)
	return ta, sent
}

// Schlummertimer: Sendspin bleibt stumm, auch wenn morgens ein Wecker klingelt und endet; erst ein neuer Anfang zählt.
func TestSleepMuteStaysAfterAlarm(t *testing.T) {
	ta, sent := sendspinApp(t, errors.New("cannot pause")) // ein Player, der nicht anhalten kann
	if ta.src.StopAll(); len(*sent) != 1 {
		t.Fatalf("Schlummertimer hält Music Assistant nicht an: %v", *sent)
	}
	ta.at("2026-10-02 07:00:00")
	ta.src.Update("alarm", "playing", nil)
	ta.src.Update("alarm", "idle", nil)
	ta.at("2026-10-02 07:00:10")
	ta.src.tick()
	if !ta.mix.Muted("sendspin") {
		t.Fatal("Musik von gestern Abend spielt nach dem Wecker")
	}
	ta.src.Update("sendspin", "idle", nil)
	ta.src.Update("sendspin", "playing", nil)
	if ta.mix.Muted("sendspin") {
		t.Fatal("neu begonnen, aber stumm")
	}
}

// Pause aus Home Assistant hält Music Assistant wirklich an; nach dem Ende des Stroms ist der nächste Anfang zu hören.
func TestSendspinRealPause(t *testing.T) {
	ta, sent := sendspinApp(t, nil)
	held := ta.src.Hold()
	if !ta.mix.Muted("sendspin") {
		t.Fatal("spielt bis zum Ende des Stroms weiter")
	}
	ta.src.Update("sendspin", "idle", nil)
	if ta.mix.Muted("sendspin") {
		t.Fatal("nach dem Anhalten noch stumm: der nächste Anfang fehlte")
	}
	ta.src.Release(held)
	if strings.Join(*sent, " ") != "pause play" {
		t.Fatalf("%v", *sent)
	}
}

// Kann der Player nicht anhalten (älter), bleibt es beim Stumm.
func TestSendspinPauseFallsBackToMute(t *testing.T) {
	ta, _ := sendspinApp(t, errors.New("unknown command"))
	held := ta.src.Hold()
	ta.src.Update("sendspin", "idle", nil)
	if !ta.mix.Muted("sendspin") {
		t.Fatal("nicht mehr stumm")
	}
	if ta.src.Release(held); ta.mix.Muted("sendspin") {
		t.Fatal("nach Play stumm")
	}
}

func TestSendspinMeta(t *testing.T) {
	ta, _ := sendspinApp(t, nil)
	ta.src.sendspinMeta(map[string]string{"title": "Song", "artist": "Band", "album": ""})
	if l := ta.src.List(); l[0].Title != "Song" || l[0].Artist != "Band" {
		t.Fatalf("%+v", l)
	}
	ta.src.Update("sendspin", "idle", nil)
	ta.src.sendspinMeta(map[string]string{"title": "Song", "artist": "Band", "album": ""})
	if l := ta.src.List(); len(l) != 0 && (l[0].State != "idle" || l[0].Title != "") {
		t.Fatalf("nach dem Ende: %+v", l)
	}
}

// Ein Dienst, der weg oder neu gestartet ist, spielt nicht mehr.
func TestDeadServiceStopsPlaying(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	old := runDir
	runDir = t.TempDir()
	t.Cleanup(func() { runDir = old })
	pid := func(n int) {
		os.WriteFile(filepath.Join(runDir, "afterparty-svc-librespot.pid"), []byte(strconv.Itoa(n)), 0o600)
	}
	active := func(want string, when string) {
		t.Helper()
		if got := ta.src.Active(); got != want {
			t.Errorf("%s: %q", when, got)
		}
	}
	pid(os.Getpid())
	ta.src.Update("spotify", "playing", nil)
	ta.src.dropDead()
	ta.src.dropDead()
	active("spotify", "läuft")
	pid(os.Getppid())
	ta.src.dropDead()
	active("", "neu gestartet")
	ta.src.Update("spotify", "playing", nil)
	ta.src.dropDead()
	active("spotify", "spielt wieder")
	os.Remove(filepath.Join(runDir, "afterparty-svc-librespot.pid"))
	ta.src.dropDead()
	active("", "ausgeschaltet")
}

// Pause trifft nur, was zu hören ist: AirPlay spielt, Music Assistant läuft stumm im Hintergrund.
func TestHoldLeavesMutedSourcesAlone(t *testing.T) {
	ta, sent := sendspinApp(t, nil)
	ta.src.Update("airplay", "playing", nil)
	held := ta.src.Hold()
	ta.src.Release(held)
	if len(*sent) != 0 || ta.mix.Muted("airplay") || !ta.mix.Muted("sendspin") {
		t.Fatalf("an Music Assistant: %v, stumm: %v", *sent, ta.mix.MutedList())
	}
	ta.src.Update("airplay", "idle", nil)
	ta.at("2026-10-01 22:00:10")
	if ta.src.tick(); ta.mix.Muted("sendspin") {
		t.Fatal("AirPlay ist zu Ende, Music Assistant bleibt stumm")
	}
}

// Nach einem Neustart ist der erste Wert der Spotify-App nur der Bezug.
func TestSpotifyVolumeAfterRestart(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	ta.vol.SetVolume(40)
	for _, v := range []string{"22938", "26214"} { // 35, 40 %
		ta.src.spotifyEvent(map[string]string{"PLAYER_EVENT": "volume_changed", "VOLUME": v})
		if l := ta.vol.level(); l < 40 || l > 50 {
			t.Fatalf("Lautstärke %d", l)
		}
	}
	if ta.vol.level() == 40 {
		t.Fatal("der zweite Schritt wirkt nicht")
	}
}

// Angehalten und dann am Telefon beendet: was dahinter stumm lief, kommt wieder.
func TestEndOfHeldSourceReleasesOthers(t *testing.T) {
	ta, _ := sendspinApp(t, nil)
	ta.src.Update("airplay", "playing", nil)
	ta.src.Hold()
	ta.src.Update("airplay", "idle", nil)
	ta.at("2026-10-01 22:00:10")
	if ta.src.tick(); ta.mix.Muted("sendspin") {
		t.Fatal("Music Assistant bleibt stumm")
	}
}

// Pause hält Music Assistant an; Tidal, das dahinter stumm lief, darf dadurch nicht zu hören sein.
func TestPauseDoesNotReleaseOthers(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 22:00:00")
	old := sendspinControl
	sendspinControl = func(string) error { return nil }
	t.Cleanup(func() { sendspinControl = old })
	ta.src.Update("tidal", "playing", nil)
	ta.src.Update("sendspin", "playing", nil)
	ta.src.Hold()
	ta.src.Update("sendspin", "idle", nil)
	ta.at("2026-10-01 22:00:10")
	if ta.src.tick(); !ta.mix.Muted("tidal") {
		t.Fatal("nach der Pause spielt Tidal")
	}
}
