package main

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// A player without root reports only for its own source; the button and other sources stay closed to it.
func TestEventAllowed(t *testing.T) {
	d := t.TempDir()
	cfg := &shellConfig{path: filepath.Join(d, "config")}
	os.WriteFile(cfg.path, []byte("AIRPLAY_UID=\"root\"\n"), 0o600)
	t.Setenv("AFTERPARTY_SPOTIFY_UID", "10955")
	t.Setenv("AFTERPARTY_AIRPLAY_UID", "10956")
	ln, err := net.Listen("unix", filepath.Join(d, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	c, err := net.Dial("unix", filepath.Join(d, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	old := peerUID
	t.Cleanup(func() { peerUID = old })
	for _, x := range []struct {
		uid  int
		src  string
		want bool
	}{{0, "button", true}, {0, "spotify", true}, {10955, "spotify", true}, {10955, "airplay", false}, {10955, "button", false},
		{10956, "airplay", false}, {10955, "", false}, {12345, "spotify", false}, {12345, "snapcast", false}} {
		peerUID = func(*net.UnixConn) (int, error) { return x.uid, nil }
		if got := eventAllowed(cfg, c, x.src); got != x.want {
			t.Errorf("uid %d for %q: %v", x.uid, x.src, got)
		}
	}
}

// A new Spotify login reaches root's file; a damaged one never replaces it.
func TestKeepSpotifyLogin(t *testing.T) {
	d := t.TempDir()
	oldData, oldRead := dataDir, readSpotifyLogin
	oldPause := spotifyLoginPause
	dataDir, spotifyLoginPause = d, 0
	t.Cleanup(func() { dataDir, readSpotifyLogin, spotifyLoginPause = oldData, oldRead, oldPause })
	t.Setenv("AFTERPARTY_SPOTIFY_UID", "10955")
	a := &app{cfg: &shellConfig{path: filepath.Join(d, "config")}}
	dst := filepath.Join(d, "librespot-cache", "credentials.json")
	src := filepath.Join(d, "copy")
	asked := make(chan bool, 9)
	readSpotifyLogin = func(uid int) ([]byte, error) {
		defer func() { asked <- true }()
		return loginFile(src)
	}
	step := func(event, content, want string) {
		t.Helper()
		os.WriteFile(src, []byte(content), 0o600)
		a.keepSpotifyLogin(event)
		select {
		case <-asked:
		case <-time.After(300 * time.Millisecond):
		}
		time.Sleep(50 * time.Millisecond)
		spotifyLoginMu.Lock()
		defer spotifyLoginMu.Unlock()
		if b, _ := os.ReadFile(dst); string(b) != want {
			t.Errorf("%s %q: %q", event, content, b)
		}
	}
	step("volume_changed", `{"a":1}`, "")
	step("session_connected", `{"a":1}`, `{"a":1}`)
	if fi, err := os.Stat(dst); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("readable for others: %v %v", fi, err)
	}
	step("playing", `{"a":2}`, `{"a":2}`)
	for _, bad := range []string{"", "{}", "[1]", `{"a":`, `{"a":"` + strings.Repeat("x", 20<<10) + `"}`} {
		step("playing", bad, `{"a":2}`)
	}
	t.Setenv("AFTERPARTY_SPOTIFY_UID", "")
	step("playing", `{"a":3}`, `{"a":2}`) // as root librespot writes the file itself
}

// AirPlay's title pipe: what somebody else put under its name is not used, and endless lines do not fill the memory.
func TestAirplayPipeAndLimits(t *testing.T) {
	old := airplayPipe
	airplayPipe = filepath.Join(t.TempDir(), "pipe")
	t.Cleanup(func() { airplayPipe = old })
	os.WriteFile(airplayPipe+".x", []byte("keep"), 0o600)
	if err := os.Symlink(airplayPipe+".x", airplayPipe); err != nil {
		t.Fatal(err)
	}
	f, err := openAirplayPipe(0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if fi, _ := os.Lstat(airplayPipe); fi.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("not a pipe: %v", fi.Mode())
	}
	var ino syscall.Stat_t
	syscall.Lstat(airplayPipe, &ino)
	g, err := openAirplayPipe(0)
	if err != nil {
		t.Fatal(err)
	}
	g.Close()
	var again syscall.Stat_t
	if syscall.Lstat(airplayPipe, &again); again.Ino != ino.Ino {
		t.Error("own pipe replaced")
	}
	long := strings.Repeat("A", 3*airplayMaxLine)
	in := long + "\n<item><type>636f7265</type><code>6d696e6d</code><length>3</length>\n<data encoding=\"base64\">\n" +
		strings.Repeat(long+"\n", 3) + "</data></item>\n" +
		"<item><type>636f7265</type><code>6d696e6d</code><length>3</length>\n<data encoding=\"base64\">\nYWJj</data></item>\n"
	var got []string
	parseAirplayMeta(bufio.NewReader(strings.NewReader(in)), func(it airplayItem) { got = append(got, string(it.Data)) })
	if len(got) != 1 || got[0] != "abc" {
		t.Errorf("%d titles, %.20q", len(got), got)
	}
}

// A flood of reports leads to one read at a time and one waiting; the last login is still kept.
func TestSpotifyLoginFlood(t *testing.T) {
	oldData, oldRead, oldPause := dataDir, readSpotifyLogin, spotifyLoginPause
	dataDir, spotifyLoginPause = t.TempDir(), 0
	t.Cleanup(func() { dataDir, readSpotifyLogin, spotifyLoginPause = oldData, oldRead, oldPause })
	t.Setenv("AFTERPARTY_SPOTIFY_UID", "10955")
	a := &app{cfg: &shellConfig{path: filepath.Join(dataDir, "config")}}
	var reads atomic.Int32
	hold := make(chan struct{})
	readSpotifyLogin = func(int) ([]byte, error) { reads.Add(1); <-hold; return []byte(`{"a":1}`), nil }
	for i := 0; i < 500; i++ {
		a.keepSpotifyLogin("playing")
	}
	close(hold)
	time.Sleep(100 * time.Millisecond)
	spotifyLoginMu.Lock()
	defer spotifyLoginMu.Unlock()
	if n := reads.Load(); n < 1 || n > 2 {
		t.Errorf("%d reads", n)
	}
}

func TestEventLimitPerUser(t *testing.T) {
	old := peerUID
	t.Cleanup(func() { peerUID = old })
	uid := 10955
	peerUID = func(*net.UnixConn) (int, error) { return uid, nil }
	t.Setenv("AFTERPARTY_SPOTIFY_UID", "10955")
	cfg := &shellConfig{path: filepath.Join(t.TempDir(), "config")}
	var l eventLimit
	c := &net.UnixConn{}
	var done []func()
	for i := 0; i < eventsPerUser; i++ {
		done = append(done, l.enter(cfg, c))
	}
	if l.enter(cfg, c) != nil {
		t.Error("no limit")
	}
	uid = 0
	if l.enter(cfg, c) == nil {
		t.Error("another user is crowded out")
	}
	done[0]()
	if uid = 10955; l.enter(cfg, c) == nil {
		t.Error("not free again")
	}
	if uid = 12345; l.enter(cfg, c) != nil {
		t.Error("a stranger is let in")
	}
}

// Values no app sends must not end the daemon.
func TestSliderNonsense(t *testing.T) {
	for _, was := range []int{-1 << 30, -1, 0, 50, 100, 101, 1 << 30} {
		for _, v := range []int{-1 << 30, -1, 0, 50, 100, 101, 1 << 30} {
			if got := followSlider(30, was, v); got < 0 || got > 100 {
				t.Errorf("%d to %d: %d", was, v, got)
			}
		}
	}
}

// Only a changed login file is read again.
func TestSpotifyLoginNew(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c")
	look := func() bool {
		fi, err := os.Lstat(p)
		if err != nil {
			t.Fatal(err)
		}
		return spotifyLoginNew(fi)
	}
	os.WriteFile(p, []byte("a"), 0o600)
	if !look() || look() {
		t.Error("first look, then unchanged")
	}
	os.WriteFile(p, []byte("ab"), 0o600)
	if !look() || look() {
		t.Error("changed once")
	}
}
