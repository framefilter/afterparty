package main

// Eine Lautstärke überall (Vorgabe; services/sendspin.sh startet sendspin-cli und sendspin-go dann mit
// --external-volume): was Music Assistant über Sendspin an Lautstärke und Stumm setzt, stellt afterpartyd am Gerät
// ein, und jede Änderung am Gerät (Drehrad, Home Assistant, Sprache) meldet es sendspin-cli (player-vol, player-mute),
// das sie dem Server meldet (sendspin-go versteht dieselben Befehle). Der Player selbst spielt mit voller Verstärkung (keine doppelte Dämpfung). Abgleich
// alle 500 ms über den Steuer-Socket (status-kv); welche Seite sich geändert hat, entscheidet die Richtung.
// Mit SENDSPIN_VOLUME="own" ist es wie bei Upstream: die Lautstärke von Music Assistant ist eine eigene Verstärkung im
// Player, unabhängig von der des Geräts.

import (
	"bufio"
	"errors"
	"io"
	"net"
	"os"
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
	meta     map[string]string // Titel, Interpret, Album; nil: der Player nennt keine
	young    bool              // der Player sagt: kein Strom, oder erst seit weniger als 3 s
}

type ssVolume struct {
	a     *app
	src   string // Quelle ("": sendspin); DLNA und Snapcast: remote_volume.go
	label string
	query func() (ssStatus, error)
	send  func(cmd string) error
	now   func() time.Time

	refuse          bool // der Wert der Gegenseite ist kein Regler, sondern ein Server ohne Gedächtnis: nicht lauter werden
	started         bool
	prevDev, prevSS ssLevel
	prevSrc         string
	want            *ssLevel // vom Server gesetzt, das Gerät meldet es noch nicht
	wantUntil       time.Time
	devVol          int // letzter Pegel des Geräts, nicht stumm (stumm meldet es 0)
	devVolKnown     bool
	zeroSince       time.Time // seit wann das Gerät eine nicht stumme 0 meldet
	before          int       // Pegel, bevor der Server ihn senkte (Durchsage, Stumm über die Lautstärke)
	beforeUntil     time.Time
}

// ssWait: so lange darf das Gerät brauchen, bis es einen Wert vom Server meldet (audio-ui über WAMP).
const ssWait = 3 * time.Second

// ssZeroHold: so lange muss eine nicht stumme 0 bleiben, bis sie als Pegel gilt. audio-ui meldet beim Stummschalten
// erst Lautstärke 0 und dann Stumm, beim Aufheben Stumm aus und dann wieder den Pegel: dazwischen ist die 0 keiner.
const ssZeroHold = 1500 * time.Millisecond

func newSsVolume(a *app) *ssVolume {
	return &ssVolume{a: a, now: time.Now,
		query: func() (ssStatus, error) { return ssQuery(ssSock()) },
		send:  func(cmd string) error { return ssSend(ssSock(), cmd) }}
}

// ssSock: Steuer-Socket des Players, der läuft (services/sendspin.sh räumt den des anderen weg).
func ssSock() string {
	if _, err := os.Lstat(sendspinGoSock); err == nil {
		return sendspinGoSock
	}
	return sendspinSock
}

// sendspinCLIConfigured: spielt sendspin-cli (nicht sendspin-go)? Dieselbe Wahl wie services/sendspin.sh.
func sendspinCLIConfigured(c *shellConfig) bool {
	return c.Get("SENDSPIN_SERVER", "") != "" && c.Get("SENDSPIN_CLIENT", "") != "go" &&
		groupEnabled(c, serviceDef{Group: "sendspin", Default: "on"})
}

func (b *ssVolume) enabled() bool {
	return b.a.cfg.Get("SENDSPIN_VOLUME", "") != "own" && b.running()
}

func (b *ssVolume) running() bool {
	return groupEnabled(b.a.cfg, serviceDef{Group: "sendspin", Default: "on"})
}

var errSendspinOff = errors.New("Sendspin is off")

// sendspinControl: "play" oder "pause" an den Server (Music Assistant), über den Player, der läuft.
var sendspinControl = func(cmd string) error { return ssSend(ssSock(), cmd) }

// Run: Abgleich alle 500 ms, die Einstellung alle 5 s neu gelesen.
func (b *ssVolume) Run() {
	on, running := false, false
	for i := 0; ; i++ {
		if i%10 == 0 {
			running = b.running()
			b.a.src.otherProtocols() // merkt sich, wann zuletzt einer an war
			if now := b.enabled(); now != on {
				on = now
				b.started, b.want = false, nil
				logf("Sendspin volume: %s", map[bool]string{true: "follows the speaker's own volume",
					false: "separate from the speaker's volume"}[on])
			}
		}
		st, err := ssStatus{}, errSendspinOff
		if running {
			st, err = b.query()
		}
		if on {
			b.sync(st, err)
		}
		if err == nil {
			b.a.src.sendspinMeta(st.meta)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func (b *ssVolume) source() string {
	if b.src == "" {
		return "sendspin"
	}
	return b.src
}

func (b *ssVolume) logf(format string, args ...any) {
	label := b.label
	if label == "" {
		label = "Sendspin"
	}
	logf(label+" volume: "+format, args...)
}

// tick: ein Abgleich. Neuer Wert vom Server -> Gerät; geändertes Gerät (oder ein Wert, den nicht der Server gesetzt
// hat, etwa nach einem Neustart von sendspin-cli) -> Server. Während das Gerät einen Serverwert noch nicht meldet,
// geht nichts zurück.
func (b *ssVolume) tick() { b.sync(b.query()) }

func (b *ssVolume) sync(st ssStatus, err error) {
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
	first, devChanged := !b.started, dev != b.prevDev
	fromServer := !first && b.newFromServer(st)
	b.prevDev, b.prevSS, b.prevSrc, b.started = dev, st.ssLevel, st.src, true
	if fromServer && st.ssLevel != dev { // auch, während das Gerät den vorigen noch nicht meldet (Regler in Bewegung)
		b.apply(st, dev)
		return
	}
	settled := b.want != nil
	if settled && dev != *b.want && b.now().Before(b.wantUntil) {
		return
	}
	// Angekommen, oder das Gerät blieb anders (Grenze, Drehrad gleich danach): es hat das letzte Wort. Ebenso beim ersten
	// Abgleich: ein alter Serverwert stellte sonst nach einem Neustart zurück, was am Drehrad eingestellt ist.
	b.want = nil
	if first || settled || devChanged || st.src != "server" {
		b.report(dev, st.ssLevel) // schickt nur, was sich unterscheidet
	}
}

// newFromServer: hat der Server seit dem letzten Abgleich etwas gesetzt?
func (b *ssVolume) newFromServer(st ssStatus) bool {
	return st.src == "server" && (st.ssLevel != b.prevSS || st.src != b.prevSrc)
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

func (b *ssVolume) apply(st ssStatus, dev ssLevel) {
	to := st.ssLevel
	back := to.vol <= b.before && b.now().Before(b.beforeUntil) // zurück auf den Pegel, von dem der Server selbst kam
	if !back && (b.refuse && to.vol > dev.vol || b.a.src.tooLoudAtStart(b.source(), dev.vol, to.vol, st.young)) {
		b.logf("%d %% refused (not from a slider), the speaker stays at %d %%", to.vol, dev.vol)
		b.want = nil
		b.report(dev, to)
		return
	}
	if to.muted { // Music Assistant schickt zum Stumm eine 0 mit: kein Pegel, das Gerät behielte sie nach dem Aufheben
		to.vol = dev.vol
	}
	if max := b.a.src.maxVolume(b.source()); to.vol > max { // gar nicht erst laut werden
		to.vol = max
	}
	if to.vol < dev.vol {
		if !b.now().Before(b.beforeUntil) || dev.vol > b.before {
			b.before = dev.vol
		}
		b.beforeUntil = b.now().Add(10 * time.Minute)
	}
	w := to
	b.want, b.wantUntil = &w, b.now().Add(ssWait)
	if to.vol != dev.vol {
		if err := b.a.vol.SetVolume(to.vol); err != nil {
			b.logf("setting the speaker to %d failed: %v", to.vol, err)
		}
	}
	if to.muted != dev.muted {
		if err := b.a.vol.SetMute(to.muted); err != nil {
			b.logf("muting the speaker failed: %v", err)
		}
	}
}

func (b *ssVolume) report(dev, ss ssLevel) {
	if dev.vol != ss.vol {
		if err := b.send("player-vol " + strconv.Itoa(dev.vol)); err != nil {
			b.logf("reporting %d failed: %v", dev.vol, err)
		}
	}
	if dev.muted != ss.muted {
		if err := b.send("player-mute " + map[bool]string{true: "on", false: "off"}[dev.muted]); err != nil {
			b.logf("reporting mute failed: %v", err)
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
	if uid, err := peerUID(c.(*net.UnixConn)); err != nil || uid != ctlOwner(sock) {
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
		case "title", "artist", "album":
			if st.meta == nil {
				st.meta = map[string]string{"title": "", "artist": "", "album": ""}
			}
			st.meta[k] = v
		case "playing_ms":
			ms, err := strconv.Atoi(v)
			st.young = err == nil && ms < 3000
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
