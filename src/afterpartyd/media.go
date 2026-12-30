package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// Medien ohne root (MEDIA_UID in der config): gst-launch wertet Medien aus dem Netz aus (Radio, Podcasts, Weck-Streams,
// Ansagen von Home Assistant, hochgeladene Klänge) mit Demuxern und Decodern von 2016 (dazu libav). Mit MEDIA_UID läuft
// es als dieser Benutzer: eigene Gruppe gleicher Nummer, keine Zusatzgruppen, keine Capabilities. $D ist nur für root
// zugänglich; gst bekommt eine lesbare Kopie der Tonkette (bin/chain-copy, neu nach jeder Änderung von
// asound-music.conf oder output.conf) und ein eigenes HOME (GStreamer-Registry). Leer gilt die Nummer des Zielgeräts (playerUID), "root" heißt root.

var (
	mediaUID    int
	mediaMu     sync.Mutex
	mediaSynced time.Time
)

func setMediaUID(v string) { mediaUID = parseUID(v) }

// playerUID: the setting, or the target's own number if it is empty (bin/player-user does the same for the services)
func playerUID(cfg *shellConfig, key string) string {
	if v := cfg.Get(key, ""); v != "" {
		return v
	}
	return os.Getenv("AFTERPARTY_" + key)
}

// toBluetooth: the sound goes to a Bluetooth speaker, through the system bus, which lets nobody but root in
func toBluetooth() bool {
	b, _ := os.ReadFile(filepath.Join(dataDir, "output.conf"))
	return bytes.Contains(b, []byte("type bluealsa"))
}

// parseUID: Benutzernummer aus der config, 0 (= root, nichts abgeben) bei leer oder ungültig
func parseUID(v string) int {
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 || n > 1<<31-2 {
		return 0
	}
	return n
}

// asMedia: cmd (gst-launch) als MEDIA_UID starten. Lässt sich die Kopie nicht anlegen, läuft es wie bisher (Ton geht vor:
// Wecker, Ansagen) und das Protokoll sagt es.
func asMedia(cmd *exec.Cmd) {
	if mediaUID == 0 || toBluetooth() {
		return
	}
	dir, home, err := mediaPrepare()
	if err != nil {
		logf("ERROR: media without root: %v - this playback runs as root", err)
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	id := uint32(mediaUID)
	cmd.SysProcAttr.Credential = &syscall.Credential{Uid: id, Gid: id, Groups: []uint32{}}
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, "ALSA_CONFIG="+filepath.Join(dir, "asound-music.conf"), "HOME="+home, "XDG_CACHE_HOME="+home,
		"GST_REGISTRY="+filepath.Join(home, "gst-registry.bin"))
}

// mediaPrepare: Kopie der Tonkette (nur nach einer Änderung) und HOME des Benutzers (ein echtes Verzeichnis, sonst neu)
func mediaPrepare() (string, string, error) {
	mediaMu.Lock()
	defer mediaMu.Unlock()
	dir := filepath.Join(runDir, "afterparty-players", "media")
	home := dir + "-home"
	var newest time.Time
	for _, f := range []string{"asound-music.conf", "output.conf"} {
		if fi, err := os.Stat(filepath.Join(dataDir, f)); err == nil && fi.ModTime().After(newest) {
			newest = fi.ModTime()
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "asound-music.conf")); err != nil || newest.After(mediaSynced) {
		if out, err := exec.Command("chain-copy", dir).CombinedOutput(); err != nil {
			return "", "", fmt.Errorf("chain-copy: %v %s", err, out)
		}
		mediaSynced = time.Now()
	}
	if fi, err := os.Lstat(home); err != nil || !fi.IsDir() || fi.Sys().(*syscall.Stat_t).Uid != uint32(mediaUID) {
		os.RemoveAll(home)
		if err := os.Mkdir(home, 0o700); err != nil {
			return "", "", err
		}
		if err := os.Lchown(home, mediaUID, mediaUID); err != nil {
			return "", "", err
		}
	}
	return dir, home, nil
}
