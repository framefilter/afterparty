package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// librespot without root (SPOTIFY_UID) works on a copy of its login in /run (services/librespot.sh); the one that lasts is
// root's, in librespot-cache (also for backups and older versions). A new login, made in a Spotify app, is brought back
// when librespot reports a connection or music. It is read as librespot's user, never by root.

var (
	spotifyLoginMu      sync.Mutex  // one read at a time
	spotifyLoginWaiting atomic.Bool // and at most one more waiting: it reads the newest anyway
	spotifyLoginPause   = 2 * time.Second
	spotifyLoginSeen    atomic.Value
)

var readSpotifyLogin = func(uid int) ([]byte, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, exe, "-read-login", strconv.Itoa(uid),
		filepath.Join(runDir, "afterparty-players", "spotify-home", "credentials.json")).Output()
}

// spotifyLoginNew: has the file changed since the last look? Spares a process at every track.
func spotifyLoginNew(fi os.FileInfo) bool {
	now := fmt.Sprint(fi.ModTime().UnixNano(), fi.Size(), fi.Sys().(*syscall.Stat_t).Ino)
	return spotifyLoginSeen.Swap(now) != any(now)
}

func writeLogin(dst string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(dst), ".login") // 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), dst)
}

func (a *app) keepSpotifyLogin(event string) {
	uid := sourceUID(a.cfg, "spotify")
	if uid == 0 || toBluetooth() || event != "session_connected" && event != "playing" {
		return
	}
	src := filepath.Join(runDir, "afterparty-players", "spotify-home", "credentials.json")
	if fi, err := os.Lstat(src); err == nil && !spotifyLoginNew(fi) {
		return
	}
	if !spotifyLoginWaiting.CompareAndSwap(false, true) {
		return
	}
	go func() {
		spotifyLoginMu.Lock()
		defer spotifyLoginMu.Unlock()
		defer time.Sleep(spotifyLoginPause)
		spotifyLoginWaiting.Store(false)
		b, err := readSpotifyLogin(uid)
		if err != nil || len(b) == 0 {
			spotifyLoginSeen.Store("") // look again next time
			logf("Spotify: the login could not be kept: %v", err)
			return
		}
		dst := filepath.Join(dataDir, "librespot-cache", "credentials.json")
		if old, _ := os.ReadFile(dst); bytes.Equal(old, b) {
			return
		}
		if err := writeLogin(dst, b); err != nil {
			spotifyLoginSeen.Store("")
			logf("Spotify: the login could not be kept: %v", err)
		}
	}()
}
