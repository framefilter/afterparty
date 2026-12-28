package main

import (
	"bytes"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"afterparty/esphomeapi"
)

// startSoundSetup: Startklang (22050 Hz Mono wie auf dem Invoke) und Gong der Hersteller-Software in einem eigenen
// System; Einhängen nachgebildet (nebenläufig: das Einhängen nach dem leisen Start läuft in einer Goroutine).
func startSoundSetup(t *testing.T) (*testApp, *soundStore, func() map[string]string) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	oldData, oldRun, oldHW, oldPoll := dataDir, runDir, hw, startQuietPoll
	dataDir, runDir = t.TempDir(), t.TempDir()
	t.Cleanup(func() { dataDir, runDir, hw, startQuietPoll, soundRoots = oldData, oldRun, oldHW, oldPoll, nil })
	sys := t.TempDir()
	soundRoots = []string{sys}
	os.MkdirAll(filepath.Join(sys, "cortana"), 0o755)
	start := filepath.Join(sys, "cortana", "S_311_d_pluggedin.wav")
	os.WriteFile(start, sineWAV(22050, 1, 16, 4.2, 300), 0o644)
	os.WriteFile(filepath.Join(sys, "cortana", "S_104_c_thinking.wav"), sineWAV(44100, 2, 16, 0.8, 880), 0o644)
	tg := targets["invoke"]
	tg.StartSound = &startSoundSpec{Path: start, Chime: filepath.Join(sys, "cortana", "S_104_c_thinking.wav")}
	hw = tg
	startQuietPoll = 20 * time.Millisecond
	s := newSoundStore()
	var mu sync.Mutex
	mounts := map[string]string{}
	s.mount = func(src, dst string) error { mu.Lock(); mounts[dst] = src; mu.Unlock(); return nil }
	s.umount = func(dst string) error { mu.Lock(); delete(mounts, dst); mu.Unlock(); return nil }
	s.mounted = func(dst string) bool { mu.Lock(); defer mu.Unlock(); _, ok := mounts[dst]; return ok }
	ta.sounds = s
	return ta, s, func() map[string]string {
		mu.Lock()
		defer mu.Unlock()
		out := map[string]string{}
		for k, v := range mounts {
			out[k] = v
		}
		return out
	}
}

// Vorgabe beim ersten Start: der Gong im Format des Originals, eingehängt; danach bleibt jede Wahl, auch "original".
// Ein schon vorher eigener Startklang bleibt.
func TestStartSoundDefaultChime(t *testing.T) {
	_, s, mounts := startSoundSetup(t)
	path := hw.StartSound.Path
	s.defaultStartSound()
	if got := s.StartSound(); got != startChime {
		t.Fatalf("Vorgabe: %q", got)
	}
	src := mounts()[path]
	b, _ := os.ReadFile(src)
	d, err := parseWAV(b)
	if err != nil || d.pcmFormat != (pcmFormat{22050, 1, 16}) || d.seconds() < 0.7 || maxAbs(d.frames[0]) < 0.3 {
		t.Fatalf("Gong: %q %+v %v", src, d.pcmFormat, err)
	}
	if err := s.SetStartSound(startOriginal); err != nil || len(mounts()) != 0 || s.StartSound() != startOriginal {
		t.Fatalf("original: %v %v", err, mounts())
	}
	s.defaultStartSound()
	if s.StartSound() != startOriginal {
		t.Fatal("Vorgabe überschreibt die Wahl")
	}

	_, s, _ = startSoundSetup(t)
	if err := s.ReplaceVendor(hw.StartSound.Path, sineWAV(48000, 2, 16, 1, 500)); err != nil {
		t.Fatal(err)
	}
	s.defaultStartSound()
	if s.StartSound() != startOwn {
		t.Fatalf("eigener Startklang ersetzt: %q", s.StartSound())
	}
}

// Aus: Stille im Format des Originals. Eigener Klang nur, wenn einer hochgeladen ist.
func TestStartSoundChoices(t *testing.T) {
	_, s, mounts := startSoundSetup(t)
	path := hw.StartSound.Path
	if err := s.SetStartSound(startOff); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(mounts()[path])
	d, err := parseWAV(b)
	if err != nil || d.pcmFormat != (pcmFormat{22050, 1, 16}) || maxAbs(d.frames[0]) != 0 || s.StartSound() != startOff {
		t.Fatalf("aus: %+v %v %q", d.pcmFormat, err, s.StartSound())
	}
	if s.SetStartSound(startOwn) == nil || s.SetStartSound("laut") == nil {
		t.Fatal("eigener Klang ohne Datei oder unbekannter Wert angenommen")
	}
}

// Eigener Klang aus "Klänge": bleibt beim Wechsel liegen; "Original" dort stellt auch die Einstellung zurück.
func TestStartSoundOwn(t *testing.T) {
	_, s, mounts := startSoundSetup(t)
	path := hw.StartSound.Path
	if err := s.ReplaceVendor(path, sineWAV(48000, 2, 16, 1, 500)); err != nil || s.StartSound() != startOwn {
		t.Fatalf("hochgeladen: %v %q", err, s.StartSound())
	}
	own := mounts()[path]
	if err := s.SetStartSound(startChime); err != nil || mounts()[path] == own {
		t.Fatalf("Gong: %v", err)
	}
	if err := s.SetStartSound(startOwn); err != nil || mounts()[path] != own {
		t.Fatalf("zurück zum eigenen: %v %v", err, mounts())
	}
	if err := s.ResetVendor(path); err != nil || s.StartSound() != startChime || s.ownStart() || mounts()[path] == "" {
		t.Fatalf("Sounds > Chime: %v %q", err, s.StartSound())
	}
}

// Der leise Start geht vor: solange er über dem Startklang liegt, wird nur gemerkt und danach eingehängt.
func TestStartSoundWaitsForQuietStart(t *testing.T) {
	_, s, mounts := startSoundSetup(t)
	path := hw.StartSound.Path
	mark := filepath.Join(runDir, "afterparty-quiet", filepath.Base(path)+".on")
	os.MkdirAll(filepath.Dir(mark), 0o755)
	os.WriteFile(mark, nil, 0o644)
	if err := s.SetStartSound(startOff); err != nil || s.StartSound() != startOff {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if len(mounts()) != 0 {
		t.Fatal("während des leisen Starts eingehängt")
	}
	os.Remove(mark)
	if !waitFor(func() bool { return strings.HasSuffix(mounts()[path], startOffFile) }) {
		t.Fatalf("nach dem leisen Start nicht eingehängt: %v", mounts())
	}
}

// Weboberfläche (Lautsprecher) und Home Assistant (Auswahl "Start-up sound") stellen dasselbe ein.
func TestStartSoundWebAndESPHome(t *testing.T) {
	ta, s, _ := startSoundSetup(t)
	oldWrap := wrapAuth
	wrapAuth = func(_ *webServer, h http.Handler) http.Handler { return h }
	t.Cleanup(func() { wrapAuth = oldWrap })
	ta.sysFn = func() sysStatus { return sysStatus{} }
	w := &webServer{app: ta.app}
	srv := httptest.NewServer(w.routes())
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/settings/device", strings.NewReader(`{"startSound":"off"}`))
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 || s.StartSound() != startOff {
		t.Fatalf("Weboberfläche: %v %q", err, s.StartSound())
	}
	if d := w.device(); d.StartSound != startOff || d.StartSoundOwn {
		t.Fatalf("gelesen: %+v", d)
	}

	es := newESPHome(ta.app)
	var sel *esphomeapi.ListEntitiesSelectResponse
	for _, e := range es.entities() {
		if x, ok := e.info.(*esphomeapi.ListEntitiesSelectResponse); ok && x.ObjectID == "start_up_sound" {
			sel = x
		}
	}
	if sel == nil || strings.Join(sel.Options, "|") != "Chime|Original|Off|Own sound" || sel.EntityCategory != esphomeapi.CategoryConfig {
		t.Fatalf("Auswahl: %+v", sel)
	}
	es.command(&esphomeapi.SelectCommandRequest{Key: esphomeKey("start_up_sound"), State: "Chime"})
	if s.StartSound() != startChime {
		t.Fatalf("aus Home Assistant: %q", s.StartSound())
	}
	if st := es.startSoundState().(*esphomeapi.SelectStateResponse); st.State != "Chime" {
		t.Fatalf("Zustand: %+v", st)
	}
	es.command(&esphomeapi.SelectCommandRequest{Key: esphomeKey("start_up_sound"), State: "Own sound"})
	if s.StartSound() != startChime {
		t.Fatal("eigener Klang ohne Datei gewählt")
	}
}

// Gong als Ausschnitt: von bis, am Ende ausgeblendet, angehoben; im Format des Originals.
func TestStartSoundChimeExcerpt(t *testing.T) {
	_, s, mounts := startSoundSetup(t)
	sp := *hw.StartSound
	sp.From, sp.To, sp.Fade, sp.GainDB = 0.2, 0.6, 0.1, 3
	hw.StartSound = &sp
	if err := s.SetStartSound(startChime); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(mounts()[sp.Path])
	d, err := parseWAV(b)
	if err != nil || d.pcmFormat != (pcmFormat{22050, 1, 16}) || math.Abs(d.seconds()-0.4) > 0.01 {
		t.Fatalf("Ausschnitt: %+v %.3f s %v", d.pcmFormat, d.seconds(), err)
	}
	ch := d.frames[0]
	if pk := maxAbs(ch[:len(ch)/2]); math.Abs(pk-0.5*math.Pow(10, 3.0/20)) > 0.03 {
		t.Fatalf("angehoben: Spitze %.3f", pk)
	}
	if tail := maxAbs(ch[len(ch)-20:]); tail > 0.02 {
		t.Fatalf("nicht ausgeblendet: %.3f", tail)
	}
}

// Nach einem Update mit anderem Gong (Ausschnitt, Lautheit) erzeugt der Start ihn neu und hängt ihn neu ein; eine
// andere Wahl bleibt unberührt.
func TestStartSoundChimeRefreshedAfterUpdate(t *testing.T) {
	_, s, mounts := startSoundSetup(t)
	s.defaultStartSound()
	path := hw.StartSound.Path
	before, _ := os.ReadFile(mounts()[path])
	sp := *hw.StartSound
	sp.GainDB = -6
	hw.StartSound = &sp
	s.defaultStartSound()
	after, _ := os.ReadFile(mounts()[path])
	if d, err := parseWAV(after); err != nil || bytes.Equal(before, after) || maxAbs(d.frames[0]) > 0.3 {
		t.Fatalf("Gong nicht erneuert: %v", err)
	}
	s.SetStartSound(startOff)
	off, _ := os.ReadFile(mounts()[path])
	sp.GainDB = 0
	s.defaultStartSound()
	if now, _ := os.ReadFile(mounts()[path]); !bytes.Equal(off, now) || s.StartSound() != startOff {
		t.Fatal("andere Wahl verändert")
	}
}

// Eingehängt zählt auch eine Ersatzdatei, die inzwischen ausgetauscht wurde ("(deleted)" in /proc/mounts): sie muss
// abgehängt werden, bevor die neue darüber kann.
func TestMountedInDeletedSource(t *testing.T) {
	m := []byte("/dev/x /usr/share/s/a.wav\\040(deleted) yaffs2 rw 0 0\n/dev/y /usr/share/s/b.wav yaffs2 rw 0 0\n")
	if !mountedIn(m, "/usr/share/s/a.wav") || !mountedIn(m, "/usr/share/s/b.wav") || mountedIn(m, "/usr/share/s/c.wav") {
		t.Fatal("Einhängepunkte falsch erkannt")
	}
}
