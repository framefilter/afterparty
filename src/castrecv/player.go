package main

import (
	"bufio"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"afterparty/mediaurl"
)

// player spielt genau einen Stream über gst-launch-1.0 (GStreamer 1.10 des Geräts). Pause und
// Fortsetzen per SIGSTOP/SIGCONT; Springen in der Zeit gibt es nicht, der Sender lädt den Stream
// dafür neu (so macht es Music Assistant).
type player struct {
	mu        sync.Mutex
	sink      string
	onChange  func()
	cmd       *exec.Cmd
	done      chan struct{} // closed when cmd has ended
	state     string        // IDLE, BUFFERING, PLAYING, PAUSED
	idle      string        // idleReason im Zustand IDLE: FINISHED, CANCELLED, ERROR
	media     map[string]any
	sessionID int
	started   time.Time
	elapsed   float64 // Sekunden bis zur letzten Pause
	uid       int     // gst-launch als dieser Benutzer (0 = root wie der Empfänger)
	home      string  // HOME des Benutzers (GStreamer-Plugin-Cache)

	gst func(url, sink string) *exec.Cmd // austauschbar für Tests
}

// killAfter: how long gst-launch may take to end after SIGTERM.
var killAfter = 3 * time.Second

func newPlayer(sink string, onChange func()) *player {
	return &player{sink: sink, onChange: onChange, state: "IDLE", gst: gstCommand}
}

func gstCommand(url, sink string) *exec.Cmd {
	return exec.Command("gst-launch-1.0", "-e", "uridecodebin", "uri="+url,
		"!", "audioconvert", "!", "audioresample", "!", "alsasink", "device="+sink)
}

// load spielt url ab; nur geprüfte Adressen erreichen gst-launch (mediaurl).
func (p *player) load(media map[string]any, url string) error {
	if err := mediaurl.Check(url); err != nil {
		return err
	}
	p.mu.Lock()
	p.killLocked()
	p.sessionID++
	p.media = media
	p.state, p.idle = "BUFFERING", ""
	p.elapsed = 0
	cmd := p.gst(url, p.sink)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C") // Meldungen von gst-launch auf Englisch
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	p.asUser(cmd)
	out, err := cmd.StdoutPipe()
	if err == nil {
		cmd.Stderr = cmd.Stdout
		err = cmd.Start()
	}
	if err != nil {
		log.Printf("gst-launch: %v", err)
		p.state, p.idle = "IDLE", "ERROR"
		p.mu.Unlock()
		p.onChange()
		return nil
	}
	p.cmd, p.done = cmd, make(chan struct{})
	done := p.done
	p.mu.Unlock()
	p.onChange()
	sc := bufio.NewScanner(out)
	sc.Split(splitLines)
	go func() {
		p.watch(cmd, sc, out)
		close(done)
	}()
	return nil
}

// asUser: gst-launch wertet Medien aus dem Netz aus (Demuxer und Decoder von 2016) und läuft deshalb ohne root,
// sobald -player-uid gesetzt ist; eigene Gruppe gleicher Nummer, keine Zusatzgruppen.
func (p *player) asUser(cmd *exec.Cmd) {
	if p.uid == 0 {
		return
	}
	id := uint32(p.uid)
	cmd.SysProcAttr.Credential = &syscall.Credential{Uid: id, Gid: id, Groups: []uint32{}}
	cmd.Env = append(cmd.Env, "HOME="+p.home, "XDG_CACHE_HOME="+p.home, "GST_REGISTRY="+p.home+"/gst-registry.bin")
}

func (p *player) watch(cmd *exec.Cmd, sc *bufio.Scanner, out io.Reader) {
	failed := false
	for sc.Scan() {
		line := sc.Text()
		if os.Getenv("CASTRECV_DEBUG") != "" {
			log.Printf("gst> %s", line)
		}
		switch {
		case strings.Contains(line, "Setting pipeline to PLAYING"):
			p.mu.Lock()
			if p.cmd == cmd && p.state == "BUFFERING" {
				p.state, p.started = "PLAYING", time.Now()
				p.mu.Unlock()
				p.onChange()
			} else {
				p.mu.Unlock()
			}
		case strings.HasPrefix(line, "ERROR"):
			failed = true
			log.Printf("gst: %s", line)
		}
	}
	io.Copy(io.Discard, out) // a line too long for the scanner: a full pipe would stop the player
	err := cmd.Wait()
	log.Printf("gst-launch exited: %v", err)
	p.mu.Lock()
	if p.cmd != cmd {
		p.mu.Unlock()
		return
	}
	p.cmd = nil
	p.state = "IDLE"
	if err != nil || failed {
		p.idle = "ERROR"
	} else {
		p.idle = "FINISHED"
	}
	p.mu.Unlock()
	p.onChange()
}

func (p *player) killLocked() {
	if p.cmd != nil {
		pid := p.cmd.Process.Pid
		syscall.Kill(-pid, syscall.SIGCONT)
		syscall.Kill(-pid, syscall.SIGTERM)
		go func(done chan struct{}) { // one that hangs would keep the output, and keep playing
			select {
			case <-done:
			case <-time.After(killAfter):
				log.Printf("gst-launch does not stop, killed")
				syscall.Kill(-pid, syscall.SIGKILL)
			}
		}(p.done)
		p.cmd = nil
	}
}

func (p *player) stop() {
	p.mu.Lock()
	had := p.cmd != nil
	p.killLocked()
	p.state, p.idle = "IDLE", "CANCELLED"
	p.mu.Unlock()
	if had {
		p.onChange()
	}
}

func (p *player) pause() {
	p.mu.Lock()
	if p.cmd == nil || p.state != "PLAYING" {
		p.mu.Unlock()
		return
	}
	p.elapsed += time.Since(p.started).Seconds()
	p.state = "PAUSED"
	syscall.Kill(-p.cmd.Process.Pid, syscall.SIGSTOP)
	p.mu.Unlock()
	p.onChange()
}

func (p *player) resume() {
	p.mu.Lock()
	if p.cmd == nil || p.state != "PAUSED" {
		p.mu.Unlock()
		return
	}
	p.started = time.Now()
	p.state = "PLAYING"
	syscall.Kill(-p.cmd.Process.Pid, syscall.SIGCONT)
	p.mu.Unlock()
	p.onChange()
}

// status liefert das Element für MEDIA_STATUS (nil, wenn noch nie etwas geladen wurde).
func (p *player) status(vol float64, muted bool) map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sessionID == 0 {
		return nil
	}
	pos := p.elapsed
	if p.state == "PLAYING" {
		pos += time.Since(p.started).Seconds()
	}
	st := map[string]any{
		"mediaSessionId": p.sessionID,
		"playbackRate":   1,
		"playerState":    p.state,
		"currentTime":    pos,
		"volume":         map[string]any{"level": vol, "muted": muted},
		"media":          p.media,
		"currentItemId":  1,
	}
	st["supportedMediaCommands"] = 1 | 4 | 8 // Pause, Lautstärke, Stumm
	if p.state == "IDLE" {
		st["idleReason"] = p.idle
	}
	return st
}

func (p *player) sessionIDNow() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sessionID
}

// splitLines trennt bei \n und \r: gst-launch schreibt den Puffer-Fortschritt mit \r.
func splitLines(data []byte, atEOF bool) (int, []byte, error) {
	if i := strings.IndexAny(string(data), "\r\n"); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// report liefert Zustand und Titel für afterpartyd: state playing | paused | buffering | idle.
func (p *player) report() map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := map[string]any{"state": map[string]string{"PLAYING": "playing", "PAUSED": "paused", "BUFFERING": "buffering"}[p.state], "title": "", "artist": "", "album": ""}
	if st["state"] == "" {
		st["state"] = "idle"
	}
	if md, ok := p.media["metadata"].(map[string]any); ok {
		for from, to := range map[string]string{"title": "title", "artist": "artist", "albumName": "album"} {
			if v, ok := md[from].(string); ok {
				st[to] = v
			}
		}
	}
	return st
}
