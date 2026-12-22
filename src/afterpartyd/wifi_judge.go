package main

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Bewertung der WLAN-Verbindung für den Wächter (wifi.go). Maßgeblich sind die Daten der Funkstrecke selbst:
// Signal (wpa_cli signal_poll), gescheiterte Sendungen (wpa_cli pktcnt_poll: TXBAD gegen TXGOOD), verpasste
// Beacons (/proc/net/wireless) und ob überhaupt noch etwas ankommt (RXGOOD). Dazu prüft der Wächter per ARP,
// ob der Router erreichbar ist: Auf ARP muss jedes Gerät im Netz antworten, auf Ping nicht (viele Router
// verwerfen ICMP). Widerspricht die Prüfung einer einwandfreien Funkstrecke, gilt die Prüfung als kaputt und
// nicht die Verbindung.

const (
	wifiHealthyDBm   = -70 // ab hier gilt das Signal als gut
	wifiWeakDBm      = -72 // darunter sucht der Wächter gelegentlich nach einem besseren Access Point
	wifiPoorDBm      = -80 // darunter ist die Verbindung allein wegen des Signals schlecht
	wifiMinTx        = 20  // so viele Sendungen braucht der Anteil gescheiterter Sendungen mindestens
	wifiBeaconLossPc = 30  // ab so viel Prozent verpasster Beacons ist die Verbindung schlecht
	beaconsPerSec    = 9.76
)

type probe struct {
	Kind       string  // "arp" oder "ping" (nur ohne arping)
	Ran        bool    // gemessen (sonst: pausiert oder kein Router bekannt)
	Sent, Recv int     // Anfragen und Antworten
	RttMs      float64 // mittlere Antwortzeit
}

func (p probe) loss() int {
	if !p.Ran || p.Sent == 0 {
		return 0
	}
	return (p.Sent - p.Recv) * 100 / p.Sent
}

// wifiSample ist eine Messung. Zähler sind seit dem Start der Schnittstelle aufsummiert; -1 = unbekannt.
type wifiSample struct {
	State, SSID, BSSID    string
	Freq, RSSI, LinkMbps  int
	Gateway               string
	TxGood, TxBad, RxGood int64
	Retry, Missed         int64
	Probe                 probe
}

func num(m map[string]string, k string) int64 {
	v, err := strconv.ParseInt(m[k], 10, 64)
	if err != nil {
		return -1
	}
	return v
}

func (s *wifiSample) setPktcnt(m map[string]string) {
	s.TxGood, s.TxBad, s.RxGood = num(m, "TXGOOD"), num(m, "TXBAD"), num(m, "RXGOOD")
	if s.TxGood < 0 || s.TxBad < 0 || s.RxGood < 0 {
		s.TxGood, s.TxBad, s.RxGood = -1, -1, -1
	}
}

// parseProcWireless liest Wiederholungen ("retry") und verpasste Beacons aus /proc/net/wireless.
func parseProcWireless(s, iface string) (retry, missed int64) {
	for _, l := range strings.Split(s, "\n") {
		f := strings.Fields(l)
		if len(f) < 11 || f[0] != iface+":" {
			continue
		}
		r, err1 := strconv.ParseInt(f[8], 10, 64)
		m, err2 := strconv.ParseInt(f[10], 10, 64)
		if err1 == nil && err2 == nil {
			return r, m
		}
	}
	return -1, -1
}

var (
	arpSentRe  = regexp.MustCompile(`Sent (\d+) probe`)
	arpRecvRe  = regexp.MustCompile(`Received (\d+) response`)
	arpReplyRe = regexp.MustCompile(`reply from .* ([0-9.]+)ms`)
	pingLossRe = regexp.MustCompile(`(\d+) packets transmitted, (\d+) (?:packets )?received`)
	pingRttRe  = regexp.MustCompile(`= [0-9.]+/([0-9.]+)/`)
)

// parseArping liest die Ausgabe von arping (busybox und iputils schreiben dasselbe Format).
func parseArping(out string) probe {
	ms, mr := arpSentRe.FindStringSubmatch(out), arpRecvRe.FindStringSubmatch(out)
	if ms == nil || mr == nil {
		return probe{}
	}
	p := probe{Ran: true}
	p.Sent, _ = strconv.Atoi(ms[1])
	p.Recv, _ = strconv.Atoi(mr[1])
	var sum float64
	rs := arpReplyRe.FindAllStringSubmatch(out, -1)
	for _, r := range rs {
		v, _ := strconv.ParseFloat(r[1], 64)
		sum += v
	}
	if len(rs) > 0 {
		p.RttMs = sum / float64(len(rs))
	}
	return p
}

// parsePing liest die Ausgabe von ping -q (nur, wenn arping fehlt).
func parsePing(out string) probe {
	m := pingLossRe.FindStringSubmatch(out)
	if m == nil {
		return probe{}
	}
	p := probe{Ran: true}
	p.Sent, _ = strconv.Atoi(m[1])
	p.Recv, _ = strconv.Atoi(m[2])
	if r := pingRttRe.FindStringSubmatch(out); r != nil {
		p.RttMs, _ = strconv.ParseFloat(r[1], 64)
	}
	return p
}

// linkView ist die Bewertung einer Messung gegenüber der vorigen.
type linkView struct {
	TxFailPct     int  // gescheiterte Sendungen in % (-1 = zu wenig Verkehr oder unbekannt)
	BeaconLossPct int  // verpasste Beacons in % (-1 = unbekannt)
	RxMoving      bool // seit der letzten Messung kam etwas an
	Healthy       bool // Funkstrecke einwandfrei
	Weak          bool // Signal schwach: nach einem besseren Access Point sehen
	Bad           bool // Verbindung schlecht
	BySignal      bool // schlecht (nur) wegen des Signals
	ProbeBroken   bool // Prüfung meldet Fehler, die Funkstrecke widerspricht
	Why, WhyEn    string
}

func delta(a, b int64) int64 {
	if a < 0 || b < 0 || b < a {
		return -1
	}
	return b - a
}

// judge bewertet cur. Hat der Access Point seit prev gewechselt, gibt es keine Differenzen.
func judge(prev, cur wifiSample, iv time.Duration, set WifiSettings) linkView {
	v := linkDeltas(prev, cur, iv)
	p := cur.Probe
	probeBad := p.Ran && (p.loss() >= set.LossPct || p.RttMs >= float64(set.RttMs))
	v.Weak = cur.RSSI != 0 && cur.RSSI <= wifiWeakDBm
	v.Healthy = cur.RSSI != 0 && cur.RSSI >= wifiHealthyDBm && v.TxFailPct < 5 && v.BeaconLossPct < 10 && v.RxMoving
	switch {
	case cur.RSSI != 0 && cur.RSSI <= wifiPoorDBm:
		v.Bad, v.BySignal = true, true
		v.Why, v.WhyEn = "Signal zu schwach", "signal too weak"
	case v.TxFailPct >= set.LossPct:
		v.Bad = true
		v.Why, v.WhyEn = strconv.Itoa(v.TxFailPct)+" % Sendungen gescheitert", strconv.Itoa(v.TxFailPct)+" % of transmissions failed"
	case v.BeaconLossPct >= wifiBeaconLossPc:
		v.Bad = true
		v.Why, v.WhyEn = strconv.Itoa(v.BeaconLossPct)+" % Beacons verpasst", strconv.Itoa(v.BeaconLossPct)+" % of beacons missed"
	case probeBad && v.Healthy:
		v.ProbeBroken = true
	case probeBad:
		v.Bad = true
		v.Why, v.WhyEn = "Router schlecht erreichbar", "router hard to reach"
	}
	return v
}

// linkDeltas: Sendefehler, verpasste Beacons und Empfang seit prev (nur am selben Access Point).
func linkDeltas(prev, cur wifiSample, iv time.Duration) linkView {
	v := linkView{TxFailPct: -1, BeaconLossPct: -1, RxMoving: true}
	if prev.BSSID != cur.BSSID {
		return v
	}
	good, bad := delta(prev.TxGood, cur.TxGood), delta(prev.TxBad, cur.TxBad)
	if good >= 0 && bad >= 0 && good+bad >= wifiMinTx {
		v.TxFailPct = int(bad * 100 / (good + bad))
	}
	if m := delta(prev.Missed, cur.Missed); m >= 0 && iv > 0 {
		v.BeaconLossPct = min(100, int(float64(m)*100/(iv.Seconds()*beaconsPerSec)))
	}
	v.RxMoving = delta(prev.RxGood, cur.RxGood) != 0
	return v
}
