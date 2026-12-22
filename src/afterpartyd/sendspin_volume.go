package main

// Eine Lautstärke überall (SENDSPIN_VOLUME="speaker"; services/sendspin.sh startet sendspin-cli dann mit
// --external-volume): was Music Assistant über Sendspin an Lautstärke und Stumm setzt, stellt afterpartyd am Gerät
// ein, und jede Änderung am Gerät (Drehrad, Home Assistant, Sprache) meldet es sendspin-cli (player-vol, player-mute),
// das sie dem Server meldet. sendspin-cli selbst spielt mit voller Verstärkung (keine doppelte Dämpfung). Abgleich
// alle 500 ms über den Steuer-Socket (status-kv); welche Seite sich geändert hat, entscheidet die Richtung.
// Ohne die Einstellung bleibt es wie bei Upstream: die Lautstärke von Music Assistant ist eine eigene Verstärkung in
// sendspin-cli, unabhängig von der des Geräts.

import (
	"bufio"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type ssLevel struct {
	vol   int
	muted bool
}

// ssStatus: Pegel von sendspin-cli, wer ihn gesetzt hat (server, local, restored, default) und ob er mit
// --external-volume läuft (sonst ist der Pegel seine eigene Verstärkung).
type ssStatus struct {
	ssLevel
	src      string
	external bool
}

type ssVolume struct {
	a     *app
	query func() (ssStatus, error)
	send  func(cmd string) error
	now   func() time.Time

	started         bool
	prevDev, prevSS ssLevel
	prevSrc         string
	want            *ssLevel // vom Server gesetzt, das Gerät meldet es noch nicht
	wantUntil       time.Time
	devVol          int // letzter Pegel des Geräts, nicht stumm (stumm meldet es 0)
	devVolKnown     bool
	zeroSince       time.Time // seit wann das Gerät eine nicht stumme 0 meldet
}

// ssWait: so lange darf das Gerät brauchen, bis es einen Wert vom Server meldet (audio-ui über WAMP).
const ssWait = 3 * time.Second

// ssZeroHold: so lange muss eine nicht stumme 0 bleiben, bis sie als Pegel gilt. audio-ui meldet beim Stummschalten
// erst Lautstärke 0 und dann Stumm, beim Aufheben Stumm aus und dann wieder den Pegel: dazwischen ist die 0 keiner.
const ssZeroHold = 1500 * time.Millisecond

func newSsVolume(a *app) *ssVolume {
	return &ssVolume{a: a, now: time.Now,
		query: func() (ssStatus, error) { return ssQuery(sendspinSock) },
		send:  func(cmd string) error { return ssSend(sendspinSock, cmd) }}
}

// sendspinCLIConfigured: spielt sendspin-cli (nicht sendspin-go)? Dieselbe Wahl wie services/sendspin.sh.
func sendspinCLIConfigured(c *shellConfig) bool {
	return c.Get("SENDSPIN_SERVER", "") != "" && c.Get("SENDSPIN_CLIENT", "") != "go" &&
		groupEnabled(c, serviceDef{Group: "sendspin", Default: "on"})
}

func (b *ssVolume) enabled() bool {
	return b.a.cfg.Get("SENDSPIN_VOLUME", "") == "speaker" && sendspinCLIConfigured(b.a.cfg)
}

// Run: Abgleich alle 500 ms, die Einstellung alle 5 s neu gelesen.
func (b *ssVolume) Run() {
	on := false
	for i := 0; ; i++ {
		if i%10 == 0 {
			if now := b.enabled(); now != on {
				on = now
				b.started, b.want = false, nil
				logf("Sendspin volume: %s", map[bool]string{true: "follows the speaker's own volume",
					false: "separate from the speaker's volume"}[on])
			}
		}
		if on {
			b.tick()
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// tick: ein Abgleich. Neuer Wert vom Server -> Gerät; geändertes Gerät (oder ein Wert, den nicht der Server gesetzt
// hat, etwa nach einem Neustart von sendspin-cli) -> Server. Während das Gerät einen Serverwert noch nicht meldet,
// geht nichts zurück.
func (b *ssVolume) tick() {
	st, err := b.query()
	if err != nil || !st.external {
		// sendspin-cli läuft nicht oder noch ohne --external-volume (Einstellung gesetzt, Dienst nicht neu
		// gestartet): sein Pegel wäre eine Verstärkung, also nichts abgleichen; beim nächsten Mal von vorn
		b.started, b.want = false, nil
		return
	}
	dev, ok := b.device(st)
	if !ok {
		return
	}
	defer func() { b.prevDev, b.prevSS, b.prevSrc, b.started = dev, st.ssLevel, st.src, true }()
	if b.want != nil {
		if dev != *b.want && b.now().Before(b.wantUntil) {
			return
		}
		b.want = nil
	}
	if st.ssLevel == dev {
		return
	}
	ssChanged := !b.started || st.ssLevel != b.prevSS || st.src != b.prevSrc
	devChanged := !b.started || dev != b.prevDev
	switch {
	case ssChanged && st.src == "server":
		b.apply(st.ssLevel, dev)
	case devChanged || st.src != "server":
		b.report(dev, st.ssLevel)
	}
}

// device: Pegel des Geräts. Stumm meldet das Gerät (audio-ui) Lautstärke 0: das ist kein Pegel. Dann gilt der letzte
// nicht stumme Wert, ohne einen solchen der von sendspin-cli (nur Stumm wird abgeglichen). Sonst ginge die 0 an Music
// Assistant und von dort (Aufheben, Durchsage-Lautstärke wiederherstellen) als echte Lautstärke zurück.
func (b *ssVolume) device(st ssStatus) (ssLevel, bool) {
	v, m, known := b.a.vol.Get()
	if !known {
		return ssLevel{}, false
	}
	if v == 0 && !m && b.devVolKnown && b.devVol > 0 {
		if b.zeroSince.IsZero() {
			b.zeroSince = b.now()
		}
		if b.now().Sub(b.zeroSince) < ssZeroHold {
			return ssLevel{}, false // wahrscheinlich zwischen zwei Ereignissen von audio-ui
		}
	} else {
		b.zeroSince = time.Time{}
	}
	switch {
	case !m:
		b.devVol, b.devVolKnown = v, true
	case b.devVolKnown:
		v = b.devVol
	default:
		v = st.vol
	}
	return ssLevel{v, m}, true
}

func (b *ssVolume) apply(to, dev ssLevel) {
	w := to
	b.want, b.wantUntil = &w, b.now().Add(ssWait)
	if to.vol != dev.vol {
		if err := b.a.vol.SetVolume(to.vol); err != nil {
			logf("Sendspin volume: setting the speaker to %d failed: %v", to.vol, err)
		}
	}
	if to.muted != dev.muted {
		if err := b.a.vol.SetMute(to.muted); err != nil {
			logf("Sendspin volume: muting the speaker failed: %v", err)
		}
	}
}

func (b *ssVolume) report(dev, ss ssLevel) {
	if dev.vol != ss.vol {
		if err := b.send("player-vol " + strconv.Itoa(dev.vol)); err != nil {
			logf("Sendspin volume: reporting %d failed: %v", dev.vol, err)
		}
	}
	if dev.muted != ss.muted {
		if err := b.send("player-mute " + map[bool]string{true: "on", false: "off"}[dev.muted]); err != nil {
			logf("Sendspin volume: reporting mute failed: %v", err)
		}
	}
}

// ssCall: eine Zeile an den Steuer-Socket von sendspin-cli, Antwort bis zum Ende (eine Anfrage je Verbindung).
func ssCall(sock, line string) ([]string, error) {
	if err := ctlSockOK(sock); err != nil {
		return nil, err
	}
	c, err := net.DialTimeout("unix", sock, time.Second)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	// das eigentliche Tor: wer sitzt am verbundenen Socket? (der Name ließe sich nach dem Prüfen tauschen)
	if uid, err := peerUID(c.(*net.UnixConn)); err != nil || uid != ctlOwner() {
		return nil, errors.New("sendspin-cli control socket: unexpected peer")
	}
	c.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.WriteString(c, line+"\n"); err != nil {
		return nil, err
	}
	var lines []string
	sc := bufio.NewScanner(io.LimitReader(c, 64<<10))
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if len(lines) == 0 || lines[0] != "ok" {
		if len(lines) > 0 {
			return nil, errors.New(lines[0])
		}
		return nil, errors.New("no reply")
	}
	return lines[1:], sc.Err()
}

func ssQuery(sock string) (ssStatus, error) {
	lines, err := ssCall(sock, "status-kv")
	if err != nil {
		return ssStatus{}, err
	}
	var st ssStatus
	have := false
	for _, l := range lines {
		k, v, _ := strings.Cut(l, "=")
		switch k {
		case "player_volume":
			n, err := strconv.Atoi(v)
			if err != nil {
				return ssStatus{}, errors.New("player_volume " + v)
			}
			st.vol, have = n, true
		case "player_muted":
			st.muted = v == "1"
		case "player_volume_source":
			st.src = v
		case "player_volume_external":
			st.external = v == "1"
		}
	}
	if !have {
		return ssStatus{}, errors.New("no player_volume in status-kv")
	}
	return st, nil
}

func ssSend(sock, cmd string) error {
	_, err := ssCall(sock, cmd)
	return err
}

// peerUID: Benutzer des Prozesses am anderen Ende eines Unix-Sockets (SO_PEERCRED, Linux ab 2.2)
var peerUID = func(c *net.UnixConn) (int, error) {
	rc, err := c.SyscallConn()
	if err != nil {
		return 0, err
	}
	var cred *syscall.Ucred
	var cerr error
	if err := rc.Control(func(fd uintptr) {
		cred, cerr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil {
		return 0, err
	}
	if cerr != nil {
		return 0, cerr
	}
	return int(cred.Uid), nil
}
