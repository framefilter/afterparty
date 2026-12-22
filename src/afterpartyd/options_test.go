package main

import (
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAudioInputs(t *testing.T) {
	d := t.TempDir()
	// so sieht /proc/asound auf dem Invoke aus
	os.WriteFile(filepath.Join(d, "cards"), []byte(` 0 [Loopback       ]: Loopback - Loopback
                      Loopback 1
 1 [marvellwm8904  ]: marvell-wm8904 - marvell-wm8904
                      marvell-wm8904
`), 0o644)
	os.WriteFile(filepath.Join(d, "pcm"), []byte(`00-00: Loopback PCM : Loopback PCM : playback 8 : capture 8
00-01: Loopback PCM : Loopback PCM : playback 8 : capture 8
01-00: marvell wm8904-hifi-0 :  : playback 1 : capture 1
01-01: nur Wiedergabe :  : playback 1
`), 0o644)
	got := audioInputs(d)
	if len(got) != 2 {
		t.Fatalf("2 Geräte erwartet (Tonkette + Codec), bekommen %+v", got)
	}
	if got[0].ID != "afterparty_mic" || !got[0].Recommended {
		t.Errorf("zuerst afterparty_mic als Vorgabe: %+v", got[0])
	}
	if got[1].ID != "plughw:1,0" || got[1].Name != "marvell-wm8904" || got[1].Card != 1 || got[1].Device != 0 {
		t.Errorf("Codec: %+v", got[1])
	}
	// ohne /proc/asound: nur die Tonkette
	if g := audioInputs(""); len(g) != 1 {
		t.Errorf("leerer Pfad (Demo): %+v", g)
	}
	if g := audioInputs(filepath.Join(d, "fehlt")); len(g) != 1 {
		t.Errorf("ohne proc: %+v", g)
	}
}

func TestLevelS16(t *testing.T) {
	if r, p := levelS16(make([]byte, 3200)); r != -120 || p != -120 {
		t.Errorf("Stille: %v %v", r, p)
	}
	b := make([]byte, 0, 3200)
	for i := 0; i < 1600; i++ { // Rechteck halber Aussteuerung: RMS = Spitze = -6 dBFS
		v := int16(16384)
		if i%2 == 1 {
			v = -16384
		}
		b = append(b, byte(v), byte(uint16(v)>>8))
	}
	if r, p := levelS16(b); r != -6 || p != -6 {
		t.Errorf("halbe Aussteuerung: %v %v", r, p)
	}
}

func TestPreviewSampleIsQuiet(t *testing.T) {
	gen := previewSample(rand.New(rand.NewSource(1)))
	peak := 0.0
	for i := 0; i < 6*48000; i++ {
		peak = math.Max(peak, math.Abs(gen(i)))
	}
	// leise (Testtöne nie laut): Spitze höchstens -12 dBFS
	if peak > 0.26 || peak < 0.05 {
		t.Errorf("Spitze %.3f", peak)
	}
}

func TestSetupDoneMigration(t *testing.T) {
	d := t.TempDir()
	old := filepath.Join(d, "alt.json")
	os.WriteFile(old, []byte(`{"timezone":"Europe/Berlin"}`), 0o600)
	if !loadStore(old).Snapshot().SetupDone {
		t.Error("vorhandene Installation ohne setupDone gilt als eingerichtet")
	}
	explicit := filepath.Join(d, "neu.json")
	os.WriteFile(explicit, []byte(`{"setupDone":false}`), 0o600)
	if loadStore(explicit).Snapshot().SetupDone {
		t.Error("setupDone:false bleibt")
	}
	if loadStore(filepath.Join(d, "fehlt.json")).Snapshot().SetupDone {
		t.Error("frische Installation: Assistent")
	}
}

func TestDiscoverUnknownKind(t *testing.T) {
	if _, err := discover("ftp"); err == nil {
		t.Error("unbekannte Art muss Fehler sein")
	}
}

// Mikrofon-Gerät: nur die Tonkette, gelistete Karten und reine Kartennummern; ALSA-Syntax (file:, tee:, {...}) nie.
// Sonst schreibt arecord als root in beliebige Dateien oder nimmt heimlich den Raum auf.
func TestMicAllowList(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "cards"), []byte(" 2 [USB            ]: USB-Audio - USB Mic\n"), 0o644)
	os.WriteFile(filepath.Join(d, "pcm"), []byte("02-00: USB Audio : USB Audio : capture 1\n"), 0o644)
	old := asoundDir
	asoundDir = d
	t.Cleanup(func() { asoundDir = old })
	for _, dev := range []string{"afterparty_mic", "default", "plughw:2,0", "hw:3,1", "hw:1", "dsnoop:0,0"} {
		if !micAllowed(dev) {
			t.Errorf("%q abgelehnt", dev)
		}
	}
	for _, dev := range []string{"file:/data/afterparty/hook.sh", "tee:afterparty_mic,/data/afterparty/log/x.log,wav",
		"file:{FILE=/tmp/x}", "file:{<inc.conf>}", "default:x", "plughw:2,0\n", "plughw:2,0,x", "null", ""} {
		if micAllowed(dev) {
			t.Errorf("%q angenommen", dev)
		}
		v := VoiceSettings{Mic: dev}
		if strings.TrimSpace(dev) != "" && strings.TrimSpace(dev) != "plughw:2,0" && v.check() == nil {
			t.Errorf("Einstellung Mikrofon %q angenommen", dev)
		}
	}
	if v := (VoiceSettings{Mic: "plughw:2,0"}); v.check() != nil {
		t.Error("gelistete Karte als Einstellung abgelehnt")
	}
}

// Pegel: fremde Geräte und ein stummgeschaltetes Mikrofon starten arecord gar nicht erst.
func TestMicLevelRefused(t *testing.T) {
	bin := t.TempDir()
	mark := filepath.Join(bin, "ran")
	os.WriteFile(filepath.Join(bin, "arecord"), []byte("#!/bin/sh\ntouch "+mark+"\nhead -c 3200 /dev/zero\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	ta := newTestApp(t, "2026-10-05 07:00:00")
	if _, err := ta.micLevel("tee:afterparty_mic,/tmp/x.log,wav"); err == nil {
		t.Error("tee: angenommen")
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("arecord lief mit fremdem Gerät")
	}
	ta.st.Update(func(s *Settings) { s.Voice.Muted = true })
	if _, err := ta.micLevel(""); err == nil {
		t.Error("stumm: trotzdem gemessen")
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("arecord lief trotz Stummschaltung")
	}
	ta.st.Update(func(s *Settings) { s.Voice.Muted = false })
	if _, err := ta.micLevel(""); err != nil {
		t.Errorf("Tonkette: %v", err)
	}
}
