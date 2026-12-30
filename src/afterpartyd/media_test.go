package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// MEDIA_UID: gst-launch (Radio, Ansagen, Weck-Streams, hochgeladene Klänge) läuft ohne root, mit lesbarer Kopie der
// Tonkette und eigenem HOME; ohne Angabe wie bisher.
func TestMediaWithoutRoot(t *testing.T) {
	d := t.TempDir()
	bin := filepath.Join(d, "bin")
	os.MkdirAll(bin, 0o755)
	os.WriteFile(filepath.Join(bin, "chain-copy"), []byte("#!/bin/sh\nmkdir -p \"$1\"; echo kopie > \"$1/asound-music.conf\"; echo x >> \""+d+"/copies\"\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	oldRun, oldData := runDir, dataDir
	runDir, dataDir = filepath.Join(d, "run"), filepath.Join(d, "data")
	os.MkdirAll(runDir, 0o755)
	os.MkdirAll(dataDir, 0o700)
	os.WriteFile(filepath.Join(dataDir, "asound-music.conf"), []byte("x"), 0o600)
	t.Cleanup(func() { runDir, dataDir = oldRun, oldData; setMediaUID("") })

	setMediaUID("")
	cmd := exec.Command("true")
	asMedia(cmd)
	if mediaUID != 0 || cmd.SysProcAttr != nil && cmd.SysProcAttr.Credential != nil {
		t.Fatal("ohne MEDIA_UID: trotzdem ein anderer Benutzer")
	}
	setMediaUID("0; rm -rf /")
	if mediaUID != 0 {
		t.Fatal("ungültige Nummer angenommen")
	}
	// eigene Nummer (chown ohne root nur auf sich selbst), als root eine andere
	uid := os.Getuid()
	if uid == 0 {
		uid = 10951
	}
	setMediaUID(strconv.Itoa(uid))
	for i := 0; i < 2; i++ {
		cmd = exec.Command("true")
		asMedia(cmd)
	}
	c := cmd.SysProcAttr.Credential
	if c == nil || c.Uid != uint32(uid) || c.Gid != uint32(uid) || len(c.Groups) != 0 {
		t.Fatalf("Benutzer: %+v", c)
	}
	want := "ALSA_CONFIG=" + filepath.Join(runDir, "afterparty-players", "media", "asound-music.conf")
	if !slices.Contains(cmd.Env, want) || !slices.ContainsFunc(cmd.Env, func(e string) bool { return strings.HasPrefix(e, "GST_REGISTRY=") }) {
		t.Fatalf("Umgebung: %v", cmd.Env)
	}
	if b, _ := os.ReadFile(filepath.Join(d, "copies")); strings.Count(string(b), "x") != 1 {
		t.Fatalf("Tonkette bei jedem Start kopiert, nicht nur nach einer Änderung: %q", b)
	}
}

// Alle drei Wege zu gst-launch (Stream, über stdin geladen, hochgeladener Klang) laufen als MEDIA_UID; der Player
// überschreibt Benutzer und Umgebung nicht.
func TestMediaGstSites(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "chain-copy"), []byte("#!/bin/sh\nmkdir -p \"$1\"\n"), 0o755)
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	oldRun := runDir
	runDir = d
	uid := os.Getuid()
	if uid == 0 {
		uid = 10951
	}
	setMediaUID(strconv.Itoa(uid))
	t.Cleanup(func() { runDir = oldRun; setMediaUID("") })
	for name, cmd := range map[string]*exec.Cmd{
		"stream": gstCommand("http://radio.example/x", "afterparty_radio"),
		"stdin":  gstStdin("afterparty_music"),
		"sound":  gstDecode(t.Context(), "/tmp/lf-sound-1"),
	} {
		playerProc(cmd)
		if cmd.SysProcAttr == nil || cmd.SysProcAttr.Credential == nil || cmd.SysProcAttr.Credential.Uid != uint32(uid) {
			t.Errorf("%s: läuft als root", name)
		}
		if !cmd.SysProcAttr.Setpgid && name != "sound" {
			t.Errorf("%s: eigene Prozessgruppe verloren", name)
		}
		if !slices.Contains(cmd.Env, "LC_ALL=C") || !slices.ContainsFunc(cmd.Env, func(e string) bool { return strings.HasPrefix(e, "ALSA_CONFIG=") }) {
			t.Errorf("%s: Umgebung %v", name, cmd.Env)
		}
	}
}

// An empty setting means the target's own number, "root" means root; to a Bluetooth speaker everything plays as root.
func TestPlayerUIDDefault(t *testing.T) {
	d := t.TempDir()
	old := dataDir
	dataDir = d
	t.Cleanup(func() { dataDir = old; setMediaUID("") })
	t.Setenv("AFTERPARTY_MEDIA_UID", "10951")
	cfg := &shellConfig{path: filepath.Join(d, "config")}
	for in, want := range map[string]int{"": 10951, `MEDIA_UID=""`: 10951, `MEDIA_UID="77"`: 77, `MEDIA_UID="root"`: 0} {
		os.WriteFile(cfg.path, []byte(in+"\n"), 0o600)
		if got := parseUID(playerUID(cfg, "MEDIA_UID")); got != want {
			t.Errorf("%q: %d, want %d", in, got, want)
		}
	}
	os.WriteFile(filepath.Join(d, "chain-copy"), []byte("#!/bin/sh\nmkdir -p \"$1\"\n"), 0o755)
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	oldRun := runDir
	runDir = d
	t.Cleanup(func() { runDir = oldRun })
	uid := os.Getuid()
	if uid == 0 {
		uid = 10951
	}
	setMediaUID(strconv.Itoa(uid))
	cmd := exec.Command("true")
	if asMedia(cmd); cmd.SysProcAttr == nil || cmd.SysProcAttr.Credential == nil {
		t.Fatal("to the speaker itself: as root")
	}
	os.WriteFile(filepath.Join(d, "output.conf"), []byte("pcm.x {\n  type bluealsa\n}\n"), 0o600)
	cmd = exec.Command("true")
	asMedia(cmd)
	if cmd.SysProcAttr != nil {
		t.Error("to a Bluetooth speaker: not as root")
	}
}
