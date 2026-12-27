package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// WLAN-Wächter: Der Invoke hängt manchmal an einem Access Point, an dem die Verbindung schlecht ist, obwohl ein
// besserer erreichbar wäre. Der Wächter bewertet die Funkstrecke (wifi_judge.go) und wechselt nur, wenn sie
// wiederholt schlecht ist, er lange genug am Access Point war und ein klar besserer bereitsteht. Jeder Wechsel
// unterbricht die Verbindung kurz; deshalb greift er nie ein, nur weil eine Messung scheitert:
//   - Antwortet der Router nicht auf die Prüfung, die Funkstrecke ist aber einwandfrei, pausiert er die Prüfung
//     (immer länger) und meldet das einmal.
//   - Ohne klar besseren Access Point bleibt er, statt neu zu verbinden.
//   - Bei schwachem Signal sucht er gelegentlich; dabei wechselt meist wpa_supplicant schon selbst.
//   - Neu verbinden lässt er nur, wenn wpa_supplicant getrennt aufgegeben hat oder nichts mehr durchkommt,
//     mit wachsender Wartezeit.

const (
	wifiBadChecks    = 3                // so viele schlechte Messungen in Folge, bevor er handelt
	wifiMinDwell     = 5 * time.Minute  // so lange bleibt er mindestens an einem Access Point
	wifiScanEvery    = 10 * time.Minute // höchstens so oft sucht er nach Access Points
	wifiRoamMarginDB = 8                // so viel besser muss das Signal eines Kandidaten sein
	wifiProbeWait    = 10 * time.Minute // erste Pause der Router-Prüfung, wenn sie der Funkstrecke widerspricht
	wifiProbeMaxWait = time.Hour
	wifiReconnWait   = 2 * time.Minute // erste Wartezeit zwischen zwei Neuverbindungen
	wifiReconnMax    = 30 * time.Minute
)

type wifiStatus struct {
	SSID          string    `json:"ssid"`
	BSSID         string    `json:"bssid"`
	FreqMHz       int       `json:"freq"`
	RSSI          int       `json:"rssi"`
	LinkMbps      int       `json:"linkMbps"`
	State         string    `json:"state"`
	Gateway       string    `json:"gateway"`
	LossPct       int       `json:"lossPct"`       // Router-Prüfung: Verlust
	RttMs         float64   `json:"rttMs"`         // Router-Prüfung: Antwortzeit
	Probe         string    `json:"probe"`         // "arp", "ping", "paused" oder ""
	TxFailPct     int       `json:"txFailPct"`     // gescheiterte Sendungen (-1 = unbekannt)
	BeaconLossPct int       `json:"beaconLossPct"` // verpasste Beacons (-1 = unbekannt)
	Good          bool      `json:"good"`
	LastCheck     time.Time `json:"lastCheck"`
	LastAction    string    `json:"lastAction"`
	Log           []string  `json:"log"`
	// dieselben auf Englisch
	LastActionEn string   `json:"lastActionEn,omitempty"`
	LogEn        []string `json:"logEn,omitempty"`
}

type wifiWatch struct {
	app *app
	mu  sync.Mutex
	S   wifiStatus
	bad map[string]time.Time // BSSID -> bis wann gemieden

	// Messung, wpa_cli, Uhr (Tests ersetzen sie)
	sample func(withProbe bool) wifiSample
	wpa    func(args ...string) string
	now    func() time.Time
	sleep  func(time.Duration)

	last      wifiSample
	lastAt    time.Time
	since     time.Time // seit wann am aktuellen Access Point
	badStreak int
	lastScan  time.Time
	stuck     int // Messungen in Folge getrennt
	reconnAt  time.Time
	reconnGap time.Duration
	probeAt   time.Time // nächste Router-Prüfung
	probeGap  time.Duration
	probeNote bool // Hinweis zur kaputten Prüfung schon gegeben
	probes    int
}

func newWifiWatch(a *app) *wifiWatch {
	w := &wifiWatch{app: a, bad: map[string]time.Time{}, wpa: wpa, now: time.Now, sleep: time.Sleep}
	w.sample = w.readSample
	return w
}

func (w *wifiWatch) Status() wifiStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.S
	s.Log = append([]string{}, w.S.Log...) // nie null
	s.LogEn = append([]string(nil), w.S.LogEn...)
	return s
}

// note hält eine Aktion des Wächters fest, deutsch und englisch (gleiche Werte).
func (w *wifiWatch) note(en, de string, args ...any) {
	w.notePair(fmt.Sprintf(en, args...), fmt.Sprintf(de, args...))
}

// notePair hält fertige Texte fest (für Werte, die je Sprache verschieden sind).
func (w *wifiWatch) notePair(msgEn, msg string) {
	logf("Wi-Fi: %s", msgEn)
	at := w.now().Format("15:04:05 ")
	w.mu.Lock()
	w.S.LastAction, w.S.LastActionEn = msg, msgEn
	w.S.Log, w.S.LogEn = lastN(append(w.S.Log, at+msg), 25), lastN(append(w.S.LogEn, at+msgEn), 25)
	w.mu.Unlock()
}

func lastN(l []string, n int) []string {
	if len(l) > n {
		return l[len(l)-n:]
	}
	return l
}

func wpa(args ...string) string {
	out, _ := exec.Command("wpa_cli", append([]string{"-i", hw.WifiIface}, args...)...).Output()
	return string(out)
}

func kv(s string) map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(s, "\n") {
		if i := strings.IndexByte(l, '='); i > 0 {
			m[l[:i]] = strings.TrimSpace(l[i+1:])
		}
	}
	return m
}

func gateway() string {
	out, _ := exec.Command("ip", "route").Output()
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) >= 3 && f[0] == "default" && f[1] == "via" {
			return f[2]
		}
	}
	return ""
}

// reach prüft, ob der Router antwortet: per ARP (muss jedes Gerät im Netz beantworten), nur ohne arping per Ping.
func reach(gw string) probe {
	if _, err := exec.LookPath("arping"); err == nil {
		out, _ := exec.Command("arping", "-c", "3", "-w", "4", "-I", hw.WifiIface, gw).CombinedOutput()
		if p := parseArping(string(out)); p.Ran {
			p.Kind = "arp"
			return p
		}
	}
	out, _ := exec.Command("ping", "-c", "3", "-W", "1", "-q", gw).CombinedOutput()
	p := parsePing(string(out))
	p.Kind = "ping"
	return p
}

// readSample misst die Verbindung (wpa_cli, /proc/net/wireless, mit withProbe auch den Router).
func (w *wifiWatch) readSample(withProbe bool) wifiSample {
	st, sp := kv(w.wpa("status")), kv(w.wpa("signal_poll"))
	s := wifiSample{State: st["wpa_state"], SSID: st["ssid"], BSSID: st["bssid"], Gateway: gateway()}
	s.Freq, _ = strconv.Atoi(st["freq"])
	s.RSSI, _ = strconv.Atoi(sp["RSSI"])
	s.LinkMbps, _ = strconv.Atoi(sp["LINKSPEED"])
	s.setPktcnt(kv(w.wpa("pktcnt_poll")))
	b, _ := os.ReadFile("/proc/net/wireless")
	s.Retry, s.Missed = parseProcWireless(string(b), hw.WifiIface)
	if withProbe && s.State == "COMPLETED" && s.Gateway != "" {
		s.Probe = reach(s.Gateway)
	}
	return s
}

func (w *wifiWatch) Run() {
	for {
		set := w.app.st.Snapshot().Wifi
		iv := set.IntervalSec
		if iv < 10 {
			iv = 10
		}
		if set.Enabled {
			w.check(set)
		}
		time.Sleep(time.Duration(iv) * time.Second)
	}
}

func (w *wifiWatch) check(set WifiSettings) {
	now := w.now()
	s := w.sample(!now.Before(w.probeAt))
	if s.Probe.Ran {
		w.probes++
	}
	if s.State != "COMPLETED" {
		w.publish(s, linkView{TxFailPct: -1, BeaconLossPct: -1}, now)
		w.disconnected(s, set, now)
		return
	}
	w.stuck, w.reconnGap = 0, 0
	if s.BSSID != w.last.BSSID {
		w.since, w.badStreak = now, 0
	}
	v := judge(w.last, s, now.Sub(w.lastAt), set)
	w.last, w.lastAt = s, now
	w.probeState(v, s.Probe, now)
	w.publish(s, v, now)
	w.react(set, s, v, now)
}

func (w *wifiWatch) publish(s wifiSample, v linkView, now time.Time) {
	pr := s.Probe.Kind
	if !s.Probe.Ran && now.Before(w.probeAt) {
		pr = "paused"
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.S.SSID, w.S.BSSID, w.S.FreqMHz, w.S.RSSI, w.S.LinkMbps, w.S.State, w.S.Gateway =
		s.SSID, s.BSSID, s.Freq, s.RSSI, s.LinkMbps, s.State, s.Gateway
	w.S.LossPct, w.S.RttMs, w.S.Probe = s.Probe.loss(), s.Probe.RttMs, pr
	w.S.TxFailPct, w.S.BeaconLossPct, w.S.Good, w.S.LastCheck = v.TxFailPct, v.BeaconLossPct, !v.Bad, now
}

// probeState pausiert die Router-Prüfung, solange sie der einwandfreien Funkstrecke widerspricht.
func (w *wifiWatch) probeState(v linkView, p probe, now time.Time) {
	switch {
	case v.ProbeBroken:
		if !w.probeNote {
			w.note("the router does not answer the reachability check although the radio link is fine: check paused, judging by radio data",
				"Router antwortet nicht auf die Erreichbarkeitsprüfung, die Funkstrecke ist aber einwandfrei: Prüfung pausiert, Bewertung nach Funkdaten")
			w.probeNote = true
		}
		w.probeGap = min(max(2*w.probeGap, wifiProbeWait), wifiProbeMaxWait)
		w.probeAt = now.Add(w.probeGap)
	case p.Ran && p.Recv > 0:
		w.probeGap, w.probeAt = 0, time.Time{}
	}
}

// react entscheidet, ob ein anderer Access Point gesucht wird.
func (w *wifiWatch) react(set WifiSettings, s wifiSample, v linkView, now time.Time) {
	if !v.Bad {
		w.badStreak = 0
	} else if w.badStreak++; w.badStreak == 1 {
		logf("Wi-Fi: poor at %s (%s, %d dBm)", s.BSSID, v.WhyEn, s.RSSI)
	}
	if !w.shouldLook(v, now) {
		return
	}
	w.lastScan = now
	if set.Stay {
		w.stay(s, v, set, now)
		return
	}
	// schlecht trotz gutem Signal (Sendefehler, Router): ein ähnlich starker Access Point genügt; sonst klar stärker
	margin, floor := wifiRoamMarginDB, -200
	if v.Bad && !v.BySignal {
		margin, floor = -5, wifiHealthyDBm
	}
	cs, moved := w.candidates(s, set)
	if moved != "" {
		w.note("wpa_supplicant switched to %s by itself", "wpa_supplicant hat selbst zu %s gewechselt", moved)
		return
	}
	for _, c := range cs {
		if c.rssi >= s.RSSI+margin && c.rssi >= floor {
			if v.Bad {
				w.avoid(s.BSSID, set)
			}
			w.roamTo(c, s, v, set, now)
			return
		}
	}
	w.stay(s, v, set, now)
}

// shouldLook: wiederholt schlecht oder schwach, lange genug am Access Point und nicht eben erst gesucht.
func (w *wifiWatch) shouldLook(v linkView, now time.Time) bool {
	look := (v.Bad && w.badStreak >= wifiBadChecks) || (v.Weak && !v.Bad)
	return look && now.Sub(w.since) >= wifiMinDwell && (w.lastScan.IsZero() || now.Sub(w.lastScan) >= wifiScanEvery)
}

// stay: kein klar besserer Access Point. Nur wenn gar nichts mehr durchkommt, neu verbinden.
func (w *wifiWatch) stay(s wifiSample, v linkView, set WifiSettings, now time.Time) {
	if !v.Bad {
		return
	}
	dead := !v.RxMoving && s.Probe.Ran && s.Probe.Recv == 0
	if !dead && set.Stay {
		return // Wechseln ist abgeschaltet, nichts zu melden
	}
	if !dead {
		w.notePair(fmt.Sprintf("poor connection at %s (%s), but no clearly better access point: staying", s.BSSID, v.WhyEn),
			fmt.Sprintf("Verbindung schlecht an %s (%s), aber kein klar besserer Access Point: bleibe", s.BSSID, v.Why))
		return
	}
	w.reconnect(set, now, "nothing gets through at %s, reconnecting", "an %s kommt nichts mehr durch, verbinde neu", s.BSSID)
}

func (w *wifiWatch) disconnected(s wifiSample, set WifiSettings, now time.Time) {
	if s.State != "DISCONNECTED" && s.State != "INACTIVE" {
		w.stuck = 0 // wpa_supplicant ist dabei (Suche, Anmeldung)
		return
	}
	if w.stuck++; w.stuck < wifiBadChecks {
		return
	}
	w.reconnect(set, now, "not connected (%s), asking wpa_supplicant to reconnect", "nicht verbunden (%s), wpa_supplicant soll neu verbinden", s.State)
}

// reconnect verbindet neu, höchstens nach Ablauf der (wachsenden) Wartezeit.
func (w *wifiWatch) reconnect(set WifiSettings, now time.Time, en, de string, arg string) {
	if now.Before(w.reconnAt) {
		return
	}
	dry := map[bool][2]string{true: {" [dry run]", " [Probelauf]"}}[set.DryRun]
	w.note(en+dry[0], de+dry[1], arg)
	if !set.DryRun {
		w.wpa("reassociate")
	}
	w.reconnGap = min(max(2*w.reconnGap, wifiReconnWait), wifiReconnMax)
	w.reconnAt, w.stuck = now.Add(w.reconnGap), 0
}

func (w *wifiWatch) avoid(bssid string, set WifiSettings) {
	w.mu.Lock()
	w.bad[bssid] = w.now().Add(time.Duration(set.PenaltyMins) * time.Minute)
	w.mu.Unlock()
}

func (w *wifiWatch) roamTo(c cand, s wifiSample, v linkView, set WifiSettings, now time.Time) {
	why, whyEn := v.Why, v.WhyEn
	if !v.Bad {
		why, whyEn = "Signal schwach", "weak signal"
	}
	dry := map[bool][2]string{true: {" [dry run]", " [Probelauf]"}}[set.DryRun]
	w.notePair(fmt.Sprintf("%s at %s (%d dBm): switching to %s (%d MHz, %d dBm)%s", whyEn, s.BSSID, s.RSSI, c.bssid, c.freq, c.rssi, dry[0]),
		fmt.Sprintf("%s an %s (%d dBm): wechsle zu %s (%d MHz, %d dBm)%s", why, s.BSSID, s.RSSI, c.bssid, c.freq, c.rssi, dry[1]))
	if set.DryRun {
		return
	}
	if out := strings.TrimSpace(w.wpa("roam", c.bssid)); !strings.HasPrefix(out, "OK") {
		w.note("switch to %s failed: %s", "Wechsel zu %s gescheitert: %s", c.bssid, out)
	}
	w.since, w.badStreak = now, 0
}

type cand struct {
	bssid string
	freq  int
	rssi  int
}

// candidates sucht Access Points desselben Netzes (ohne den aktuellen und gemiedene), beste zuerst. Wechselt
// wpa_supplicant nach der Suche selbst, liefert moved den neuen Access Point.
func (w *wifiWatch) candidates(s wifiSample, set WifiSettings) (out []cand, moved string) {
	w.wpa("scan")
	w.sleep(4 * time.Second)
	if b := kv(w.wpa("status"))["bssid"]; b != "" && b != s.BSSID {
		return nil, b
	}
	for i, l := range strings.Split(w.wpa("scan_results"), "\n") {
		f := strings.Split(l, "\t")
		if i == 0 || len(f) < 5 || f[4] != s.SSID || f[0] == s.BSSID {
			continue
		}
		fr, _ := strconv.Atoi(f[1])
		rs, _ := strconv.Atoi(f[2])
		w.mu.Lock()
		until := w.bad[f[0]]
		w.mu.Unlock()
		if w.now().Before(until) {
			continue
		}
		out = append(out, cand{f[0], fr, rs})
	}
	sort.Slice(out, func(i, j int) bool {
		if set.Prefer5GHz && (out[i].freq > 4000) != (out[j].freq > 4000) {
			return out[i].freq > 4000
		}
		return out[i].rssi > out[j].rssi
	})
	return out, ""
}

type apInfo struct {
	BSSID   string `json:"bssid"`
	FreqMHz int    `json:"freq"`
	RSSI    int    `json:"rssi"`
	Current bool   `json:"current"`
	Avoided int    `json:"avoidedMins"` // so lange meidet der Wächter diesen Access Point noch
}

// Scan listet alle Access Points des eigenen Netzes (gleiche SSID).
func (w *wifiWatch) Scan() []apInfo {
	cur := kv(w.wpa("status"))
	w.wpa("scan")
	w.sleep(4 * time.Second)
	out := []apInfo{}
	for i, l := range strings.Split(w.wpa("scan_results"), "\n") {
		f := strings.Split(l, "\t")
		if i == 0 || len(f) < 5 || f[4] != cur["ssid"] {
			continue
		}
		fr, _ := strconv.Atoi(f[1])
		rs, _ := strconv.Atoi(f[2])
		a := apInfo{BSSID: f[0], FreqMHz: fr, RSSI: rs, Current: f[0] == cur["bssid"]}
		w.mu.Lock()
		if until := w.bad[f[0]]; w.now().Before(until) {
			a.Avoided = int(until.Sub(w.now()).Minutes()) + 1
		}
		w.mu.Unlock()
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RSSI > out[j].RSSI })
	return out
}

// RoamTo wechselt von Hand zu einem Access Point.
func (w *wifiWatch) RoamTo(bssid string) error {
	if !regexp.MustCompile(`^[0-9a-fA-F]{2}(:[0-9a-fA-F]{2}){5}$`).MatchString(bssid) {
		return uiErrorf("invalid BSSID", "ungültige BSSID")
	}
	w.note("manual switch to %s", "Wechsel von Hand zu %s", bssid)
	out := strings.TrimSpace(w.wpa("roam", bssid))
	if !strings.HasPrefix(out, "OK") {
		return fmt.Errorf("wpa_cli: %s", out)
	}
	return nil
}
