package main

// Eine Lautstärke auch mit DLNA und Snapcast: beide dämpften selbst, als zweite Lautstärke hinter der des Geräts. Jetzt
// merken sie ihren Pegel nur (tools/patches/gmrender-external-volume.patch, snapclient --mixer script), und der Abgleich
// ist derselbe wie mit Music Assistant (ssVolume).

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// pushed merkt, was von hier kam: liest man es zurück, hat es nicht die Gegenseite gesetzt. Dreht jemand am Drehrad, kommen
// auch ältere Werte noch verspätet zurück (echoWindow): sie gelten als der letzte.
type pushed struct {
	level ssLevel
	ok    bool
	sent  map[ssLevel]time.Time
}

const echoWindow = 2 * time.Second

func (p *pushed) push(l ssLevel, now time.Time) {
	if p.sent == nil {
		p.sent = map[ssLevel]time.Time{}
	}
	for k, t := range p.sent {
		if now.Sub(t) > echoWindow {
			delete(p.sent, k)
		}
	}
	p.level, p.ok = l, true
	p.sent[l] = now
}

func (p *pushed) status(l ssLevel, now time.Time) ssStatus {
	t, echo := p.sent[l]
	if p.ok && (l == p.level || echo && now.Sub(t) <= echoWindow) {
		return ssStatus{ssLevel: p.level, src: "local", external: true}
	}
	p.ok, p.sent = false, nil
	return ssStatus{ssLevel: l, src: "server", external: true}
}

// parseLevel: Befehl von ssVolume.report ("player-vol 30", "player-mute on") auf l angewandt.
func parseLevel(cmd string, l ssLevel) (ssLevel, error) {
	k, v, _ := strings.Cut(cmd, " ")
	switch k {
	case "player-vol":
		n, err := strconv.Atoi(v)
		l.vol = n
		return l, err
	case "player-mute":
		l.muted = v == "on"
		return l, nil
	}
	return l, errors.New("unknown command " + cmd)
}

// ---- DLNA: gmediarender über UPnP (RenderingControl) ----

const (
	dlnaPort    = "49494" // services/gmrender.sh
	dlnaService = "urn:schemas-upnp-org:service:RenderingControl:1"
)

type dlnaVolume struct {
	a     *app
	b     *ssVolume
	url   func() string
	hc    *http.Client
	level ssLevel // zuletzt gelesen oder gesetzt
	mine  pushed
}

func newDlnaVolume(a *app) *dlnaVolume {
	d := &dlnaVolume{a: a, url: dlnaURL, hc: &http.Client{Timeout: 2 * time.Second}}
	d.b = &ssVolume{a: a, src: "upnp", label: "DLNA", now: time.Now, query: d.query, send: d.send}
	return d
}

// dlnaURL: libupnp lauscht nur auf der Adresse seiner Schnittstelle.
func dlnaURL() string {
	ni, err := net.InterfaceByName(hw.WifiIface)
	if err != nil {
		return ""
	}
	addrs, _ := ni.Addrs()
	for _, ad := range addrs {
		if n, ok := ad.(*net.IPNet); ok && n.IP.To4() != nil {
			return "http://" + net.JoinHostPort(n.IP.String(), dlnaPort) + "/upnp/control/rendercontrol1"
		}
	}
	return ""
}

func (d *dlnaVolume) Run() {
	on := false
	for i := 0; ; i++ {
		if i%5 == 0 {
			on = groupEnabled(d.a.cfg, serviceDef{Group: "upnp", Default: "on"})
		}
		if on {
			d.b.tick()
		} else {
			d.b.started = false
		}
		time.Sleep(time.Second)
	}
}

func (d *dlnaVolume) query() (ssStatus, error) {
	v, err := d.call("GetVolume", "", "CurrentVolume")
	if err != nil {
		return ssStatus{}, err
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > 100 {
		return ssStatus{}, errors.New("CurrentVolume " + v)
	}
	m, err := d.call("GetMute", "", "CurrentMute")
	if err != nil {
		return ssStatus{}, err
	}
	d.level = ssLevel{n, m == "1"}
	return d.mine.status(d.level, d.b.now()), nil
}

func (d *dlnaVolume) send(cmd string) error {
	l, err := parseLevel(cmd, d.level)
	if err != nil {
		return err
	}
	if l.vol != d.level.vol {
		_, err = d.call("SetVolume", fmt.Sprintf("<DesiredVolume>%d</DesiredVolume>", l.vol), "")
	} else if l.muted != d.level.muted {
		_, err = d.call("SetMute", "<DesiredMute>"+map[bool]string{true: "1", false: "0"}[l.muted]+"</DesiredMute>", "")
	}
	if err == nil {
		d.level = l
		d.mine.push(l, d.b.now())
	}
	return err
}

// call: eine SOAP-Aktion; want: das Element der Antwort, dessen Text zurückkommt.
func (d *dlnaVolume) call(action, args, want string) (string, error) {
	u := d.url()
	if u == "" {
		return "", errors.New("no address yet")
	}
	body := `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" ` +
		`s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:` + action + ` xmlns:u="` + dlnaService +
		`"><InstanceID>0</InstanceID><Channel>Master</Channel>` + args + `</u:` + action + `></s:Body></s:Envelope>`
	req, err := http.NewRequest(http.MethodPost, u, strings.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPACTION", `"`+dlnaService+"#"+action+`"`)
	r, err := d.hc.Do(req)
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, 16<<10))
	if err != nil || r.StatusCode != http.StatusOK {
		return "", errors.Join(err, fmt.Errorf("%s: %s", action, r.Status))
	}
	if want == "" {
		return "", nil
	}
	m := regexp.MustCompile("<" + want + `>\s*(\d+)\s*</`).FindSubmatch(b)
	if m == nil {
		return "", errors.New(action + ": no " + want)
	}
	return string(m[1]), nil
}

// ---- Snapcast: snapclient meldet (bin/snapcast-volume), gesetzt wird am snapserver ----

const (
	snapControlPort = "1705"
	snapRetry       = 30 * time.Second
)

// snapVolume: kennt der Server den Pegel des Geräts (linked), gilt sein Regler genau; sonst folgt das Gerät ihm
// schrittweise (followSlider).
type snapVolume struct {
	a   *app
	b   *ssVolume
	rpc func(l ssLevel) error

	mu     sync.Mutex
	on     bool    // Snapcast ist eingeschaltet
	level  ssLevel // des Servers
	known  bool
	linked bool
	loud   bool // auf einmal auf 100: der Server hat seine Einstellungen verloren, kein Regler
	mine   pushed
	retry  time.Time
}

func newSnapVolume(a *app) *snapVolume {
	s := &snapVolume{a: a}
	s.rpc = s.setClient
	s.b = &ssVolume{a: a, src: "snapcast", label: "Snapcast", now: time.Now, query: s.query, send: s.send}
	return s
}

// snapLevel: --volume <0..1> --mute <true|false>
func snapLevel(args []string) (ssLevel, bool) {
	if len(args) != 4 || args[0] != "--volume" || args[2] != "--mute" {
		return ssLevel{}, false
	}
	f, err := strconv.ParseFloat(args[1], 64)
	if err != nil || !(f >= 0 && f <= 1) {
		return ssLevel{}, false
	}
	return ssLevel{int(f*100 + 0.5), args[3] == "true"}, true
}

// event: der Regler am Server wurde bewegt (oder snapclient hat sich verbunden).
func (s *snapVolume) event(args []string) {
	to, ok := snapLevel(args)
	if !ok {
		return
	}
	s.mu.Lock()
	was, had, linked := s.level, s.known, s.linked
	s.level, s.known, s.on = to, true, true
	if !had {
		s.retry = time.Time{}
	}
	s.loud = had && to.vol == 100 && was.vol <= 80
	loud := s.loud
	s.mu.Unlock()
	if !had || linked || loud { // erster Wert und Sprung auf 100: nur der Bezug; verbunden: Run gleicht ab
		return
	}
	dev, _, ok := s.a.vol.Get()
	if ok && was.vol != to.vol && !to.muted {
		logErr("Snapcast volume", s.a.vol.SetVolume(min(followSlider(dev, was.vol, to.vol), max(dev, s.a.src.maxVolume("snapcast")))))
	}
	if was.muted != to.muted {
		logErr("Snapcast mute", s.a.vol.SetMute(to.muted))
	}
}

func (s *snapVolume) Run() {
	for i := 0; ; i++ {
		if i%10 == 0 {
			on := groupEnabled(s.a.cfg, serviceDef{Group: "snapcast", Default: "off"})
			s.mu.Lock()
			s.on = on
			if !on {
				s.known, s.linked = false, false
			}
			s.mu.Unlock()
		}
		s.tick()
		time.Sleep(500 * time.Millisecond)
	}
}

func (s *snapVolume) tick() {
	s.mu.Lock()
	on, try := s.on, !s.linked && !s.b.now().Before(s.retry) // auch bevor snapclient etwas meldet (Neustart von afterpartyd)
	s.mu.Unlock()
	if !on {
		return
	}
	if try {
		s.link()
	}
	s.b.tick()
}

// link: dem Server den Pegel des Geräts melden. Geht das, sind beide gleich und der Regler gilt genau.
func (s *snapVolume) link() {
	v, m, ok := s.a.vol.Get()
	if !ok || m {
		return
	}
	l := ssLevel{v, m}
	err := s.rpc(l)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		if s.retry.IsZero() {
			logf("Snapcast volume: the server's control port does not answer, following its slider in steps: %v", err)
		}
		s.retry = s.b.now().Add(snapRetry)
		return
	}
	s.level, s.known, s.linked, s.retry = l, true, true, time.Time{}
	s.mine.push(l, s.b.now())
}

func (s *snapVolume) query() (ssStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.linked {
		return ssStatus{}, errors.New("not linked")
	}
	st := s.mine.status(s.level, s.b.now())
	s.b.refuse = s.loud
	return st, nil
}

func (s *snapVolume) send(cmd string) error {
	s.mu.Lock()
	l, err := parseLevel(cmd, s.level)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	err = s.rpc(l)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.linked, s.retry = false, s.b.now().Add(snapRetry)
		return err
	}
	s.level, s.loud = l, false
	s.mine.push(l, s.b.now())
	return nil
}

// setClient: Client.SetVolume am Steuer-Port des snapservers (JSON-RPC, eine Zeile je Nachricht).
func (s *snapVolume) setClient(l ssLevel) error {
	host := s.a.cfg.Get("SNAPCAST_SERVER", "")
	if host == "" {
		return errors.New("SNAPCAST_SERVER is not set")
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	mac, err := os.ReadFile("/sys/class/net/" + hw.WifiIface + "/address")
	if err != nil {
		return err
	}
	return snapSetVolume(net.JoinHostPort(host, snapControlPort), strings.ReplaceAll(strings.TrimSpace(string(mac)), ":", ""), l)
}

func snapSetVolume(addr, client string, l ssLevel) error {
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	req, _ := json.Marshal(map[string]any{"id": 1, "jsonrpc": "2.0", "method": "Client.SetVolume",
		"params": map[string]any{"id": client, "volume": map[string]any{"muted": l.muted, "percent": l.vol}}})
	if _, err := c.Write(append(req, '\r', '\n')); err != nil {
		return err
	}
	sc := bufio.NewScanner(io.LimitReader(c, 1<<20))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() { // dazwischen können Meldungen über andere kommen
		var r struct {
			ID    int
			Error *struct{ Message string }
		}
		if json.Unmarshal(sc.Bytes(), &r) != nil || r.ID != 1 {
			continue
		}
		if r.Error != nil {
			return errors.New(r.Error.Message)
		}
		return nil
	}
	return errors.Join(errors.New("no answer"), sc.Err())
}
