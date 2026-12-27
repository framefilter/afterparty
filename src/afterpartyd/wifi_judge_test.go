package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

var wifiDefaults = WifiSettings{Enabled: true, IntervalSec: 20, LossPct: 20, RttMs: 150, PenaltyMins: 30}

func TestParseArping(t *testing.T) {
	out := "ARPING 192.168.1.1 from 192.168.1.20 wlan0\n" +
		"Unicast reply from 192.168.1.1 [00:11:22:33:44:55]  7.190ms\n" +
		"Unicast reply from 192.168.1.1 [00:11:22:33:44:55]  6.810ms\n" +
		"Sent 3 probes (1 broadcast(s))\nReceived 2 response(s)\n"
	p := parseArping(out)
	if !p.Ran || p.Sent != 3 || p.Recv != 2 || p.RttMs < 6.9 || p.RttMs > 7.1 {
		t.Fatalf("%+v", p)
	}
	if p := parseArping("Sent 3 probes (3 broadcast(s))\nReceived 0 response(s)\n"); p.Recv != 0 || p.Sent != 3 || p.loss() != 100 {
		t.Fatalf("%+v", p)
	}
	if p := parseArping("arping: bad interface\n"); p.Ran {
		t.Fatalf("Fehlausgabe als Messung gewertet: %+v", p)
	}
}

func TestParseLinkCounters(t *testing.T) {
	proc := "Inter-| sta-|   Quality        |   Discarded packets               | Missed | WE\n" +
		" face | tus | link level noise |  nwid  crypt   frag  retry   misc | beacon | 22\n" +
		" wlan0: 0002    5.  -49.  -91.       0      0 165803413      3      4        7\n" +
		"  p2p0: 0003    0     0     0        0      0      0      0      0        0\n"
	retry, missed := parseProcWireless(proc, "wlan0")
	if retry != 3 || missed != 7 {
		t.Fatalf("retry %d missed %d", retry, missed)
	}
	if r, m := parseProcWireless(proc, "wlan9"); r != -1 || m != -1 {
		t.Fatalf("fehlende Schnittstelle: %d %d", r, m)
	}
	s := wifiSample{}
	s.setPktcnt(kv("TXGOOD=5091145\nTXBAD=2\nRXGOOD=6367352\n"))
	if s.TxGood != 5091145 || s.TxBad != 2 || s.RxGood != 6367352 {
		t.Fatalf("%+v", s)
	}
	s.setPktcnt(kv("FAIL\n"))
	if s.TxGood != -1 {
		t.Fatalf("FAIL nicht erkannt: %+v", s)
	}
}

// sample baut eine Messung am Access Point bssid; prev liefert die Zähler davor.
func sample(bssid string, rssi int, txGood, txBad, rx int64, p probe) wifiSample {
	return wifiSample{State: "COMPLETED", SSID: "Home", BSSID: bssid, Freq: 5180, RSSI: rssi,
		TxGood: txGood, TxBad: txBad, RxGood: rx, Retry: -1, Missed: -1, Probe: p}
}

func TestJudge(t *testing.T) {
	iv := 20 * time.Second
	prev := sample("a", -49, 1000, 0, 1000, probe{})
	ok := probe{Ran: true, Sent: 3, Recv: 3, RttMs: 7}
	none := probe{Ran: true, Sent: 3, Recv: 0}
	cases := []struct {
		name              string
		cur               wifiSample
		bad, broken, weak bool
	}{
		{"gut", sample("a", -49, 1100, 0, 1200, ok), false, false, false},
		// Router antwortet nicht, Funk aber einwandfrei (Signal stark, keine Sendefehler, Empfang läuft): Messung kaputt
		{"Prüfung kaputt", sample("a", -49, 1100, 0, 1200, none), false, true, false},
		{"Sendefehler", sample("a", -60, 1100, 60, 1200, ok), true, false, false},
		{"Signal zu schwach", sample("a", -82, 1100, 0, 1200, ok), true, false, true},
		{"schwach, sonst gut", sample("a", -74, 1100, 0, 1200, ok), false, false, true},
		// Router weg und kein Empfang: die Verbindung trägt nicht mehr
		{"tot", sample("a", -65, 1000, 0, 1000, none), true, false, false},
		{"langsam bei schwachem Funk", sample("a", -71, 1100, 3, 1200, probe{Ran: true, Sent: 3, Recv: 3, RttMs: 400}), true, false, false},
	}
	for _, c := range cases {
		v := judge(prev, c.cur, iv, wifiDefaults)
		if v.Bad != c.bad || v.ProbeBroken != c.broken || v.Weak != c.weak {
			t.Errorf("%s: %+v", c.name, v)
		}
	}
	// anderer Access Point: keine Differenzen über den Wechsel hinweg
	v := judge(prev, sample("b", -50, 10, 5, 10, ok), iv, wifiDefaults)
	if v.Bad || v.TxFailPct != -1 {
		t.Errorf("Wechsel: %+v", v)
	}
}

// fakeAir spielt das Funknetz für den Wächter: Messungen, wpa_cli und die Uhr.
type fakeAir struct {
	t      time.Time
	cur    wifiSample
	scan   string
	cmds   []string
	tx, rx int64
	txBad  int64
	reply  bool // Router antwortet auf die Prüfung
	state  string
	still  bool // nichts kommt mehr durch (Zähler stehen)
}

func newFakeAir() *fakeAir {
	return &fakeAir{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), reply: true, state: "COMPLETED",
		cur: sample("aa:aa:aa:aa:aa:01", -49, 0, 0, 0, probe{})}
}

func (f *fakeAir) sample(withProbe bool) wifiSample {
	if !f.still {
		f.tx += 100
		f.rx += 100
	}
	s := f.cur
	s.State, s.TxGood, s.TxBad, s.RxGood = f.state, f.tx, f.txBad, f.rx
	s.Probe = probe{}
	if withProbe {
		s.Probe = probe{Ran: true, Sent: 3}
		if f.reply {
			s.Probe.Recv, s.Probe.RttMs = 3, 5
		}
	}
	return s
}

func (f *fakeAir) wpa(args ...string) string {
	f.cmds = append(f.cmds, strings.Join(args, " "))
	switch args[0] {
	case "scan_results":
		return "bssid / frequency / signal level / flags / ssid\n" + f.scan
	case "roam":
		f.cur.BSSID = args[1]
		return "OK\n"
	}
	return "OK\n"
}

func (f *fakeAir) watch() *wifiWatch {
	w := newWifiWatch(nil)
	w.sample, w.wpa, w.now, w.sleep = f.sample, f.wpa, func() time.Time { return f.t }, func(d time.Duration) { f.t = f.t.Add(d) }
	return w
}

// run lässt den Wächter n Prüfungen im Abstand der Einstellung machen.
func (f *fakeAir) run(w *wifiWatch, set WifiSettings, n int) {
	for i := 0; i < n; i++ {
		w.check(set)
		f.t = f.t.Add(time.Duration(set.IntervalSec) * time.Second)
	}
}

// acted zählt wpa_cli-Befehle: "roam" alle Wechsel, "roam <bssid>" die zu einem bestimmten.
func (f *fakeAir) acted(prefix string) int {
	n := 0
	for _, c := range f.cmds {
		if c == prefix || strings.HasPrefix(c, prefix+" ") {
			n++
		}
	}
	return n
}

func scanLine(bssid string, freq, rssi int) string {
	return fmt.Sprintf("%s\t%d\t%d\t[WPA2-PSK-CCMP][ESS]\tHome\n", bssid, freq, rssi)
}

// Der Fehler vom Gerät: Der Router beantwortet keine Pings, das Signal ist stark. Früher wechselte der Wächter
// deshalb etwa jede Minute den Access Point oder verband neu (jedes Mal ein kurzer Ausfall).
func TestGuardIgnoresBrokenProbe(t *testing.T) {
	f := newFakeAir()
	f.reply = false
	f.scan = scanLine("aa:aa:aa:aa:aa:02", 2437, -56)
	w := f.watch()
	f.run(w, wifiDefaults, 180) // eine Stunde
	if n := f.acted("roam") + f.acted("reassociate"); n != 0 {
		t.Fatalf("%d Wechsel/Neuverbindungen bei gutem Funk: %v", n, f.cmds)
	}
	st := w.Status()
	if !st.Good || st.Probe != "paused" {
		t.Fatalf("Status %+v", st)
	}
	logs := strings.Join(st.Log, "\n")
	if strings.Count(logs, "Router") != 1 {
		t.Fatalf("Hinweis zur Prüfung nicht genau einmal:\n%s", logs)
	}
	// Die Prüfung läuft gedrosselt weiter, nicht bei jedem Durchlauf
	if w.probes > 20 {
		t.Fatalf("%d Prüfungen in einer Stunde trotz kaputter Prüfung", w.probes)
	}
}

func TestGuardRoamsOnRealFailure(t *testing.T) {
	f := newFakeAir()
	f.cur.RSSI = -66
	f.scan = scanLine("aa:aa:aa:aa:aa:02", 5180, -52) + scanLine("aa:aa:aa:aa:aa:03", 2412, -60)
	w := f.watch()
	f.run(w, wifiDefaults, 20) // erst eine Weile gut, damit die Mindestverweildauer erfüllt ist
	f.txBad = 0
	bad := func() { f.txBad += 50 } // ein Drittel der Sendungen scheitert
	for i := 0; i < 2; i++ {
		bad()
		f.run(w, wifiDefaults, 1)
	}
	if f.acted("roam") != 0 {
		t.Fatalf("schon nach zwei schlechten Messungen gewechselt: %v", f.cmds)
	}
	bad()
	f.run(w, wifiDefaults, 1)
	if f.acted("roam aa:aa:aa:aa:aa:02") != 1 {
		t.Fatalf("nicht zum klar besseren AP gewechselt: %v", f.cmds)
	}
	// Nach dem Wechsel: Mindestverweildauer, kein Hin und Her
	for i := 0; i < 10; i++ {
		bad()
		f.run(w, wifiDefaults, 1)
	}
	if n := f.acted("roam"); n != 1 {
		t.Fatalf("%d Wechsel innerhalb der Verweildauer: %v", n, f.cmds)
	}
}

func TestGuardStaysWithoutBetterAP(t *testing.T) {
	f := newFakeAir()
	f.cur.RSSI = -80
	f.scan = scanLine("aa:aa:aa:aa:aa:02", 2437, -77) // nur 3 dB besser
	w := f.watch()
	f.run(w, wifiDefaults, 60)
	if n := f.acted("roam") + f.acted("reassociate"); n != 0 {
		t.Fatalf("ohne klar besseren AP gehandelt: %v", f.cmds)
	}
	if n := f.acted("scan"); n > 3 {
		t.Fatalf("%d Suchläufe in 20 Minuten", n)
	}
}

func TestGuardReconnectsOnlyWhenIdle(t *testing.T) {
	f := newFakeAir()
	f.state = "ASSOCIATING" // wpa_supplicant arbeitet selbst daran
	w := f.watch()
	f.run(w, wifiDefaults, 10)
	if f.acted("reassociate") != 0 {
		t.Fatalf("in laufende Verbindung eingegriffen: %v", f.cmds)
	}
	f.state = "DISCONNECTED"
	f.run(w, wifiDefaults, 3)
	if f.acted("reassociate") != 1 {
		t.Fatalf("getrennt nicht neu verbunden: %v", f.cmds)
	}
	f.run(w, wifiDefaults, 3)
	if f.acted("reassociate") != 1 {
		t.Fatalf("ohne Wartezeit erneut verbunden: %v", f.cmds)
	}
}

func TestGuardDryRunOnlyLogs(t *testing.T) {
	f := newFakeAir()
	f.cur.RSSI = -84
	f.scan = scanLine("aa:aa:aa:aa:aa:02", 5180, -55)
	w := f.watch()
	set := wifiDefaults
	set.DryRun = true
	f.run(w, set, 40)
	if n := f.acted("roam") + f.acted("reassociate"); n != 0 {
		t.Fatalf("Probelauf hat gehandelt: %v", f.cmds)
	}
	if !strings.Contains(strings.Join(w.Status().LogEn, "\n"), "dry run") {
		t.Fatalf("Probelauf nicht protokolliert: %v", w.Status().LogEn)
	}
}

// Nicht wechseln (Schalter in Home Assistant): ein viel besserer Access Point bleibt ungenutzt, eine tote Verbindung wird
// trotzdem neu aufgebaut.
func TestGuardStayStillReconnects(t *testing.T) {
	f := newFakeAir()
	f.cur.RSSI = -84
	f.scan = scanLine("aa:aa:aa:aa:aa:02", 5180, -55)
	w, set := f.watch(), wifiDefaults
	set.Stay = true
	f.run(w, set, 40)
	if f.acted("roam") != 0 {
		t.Fatalf("gewechselt: %v", f.cmds)
	}
	f.reply, f.still = false, true
	f.run(w, set, 40)
	if f.acted("roam") != 0 || f.acted("reassociate") == 0 {
		t.Fatalf("tote Verbindung: %v", f.cmds)
	}
}

// Verbunden, aber nichts kommt mehr durch und kein anderer Access Point: neu verbinden, mit wachsender Wartezeit.
func TestGuardReconnectsDeadLink(t *testing.T) {
	f := newFakeAir()
	f.cur.RSSI = -65
	w := f.watch()
	f.run(w, wifiDefaults, 20)
	f.reply, f.still = false, true
	f.run(w, wifiDefaults, 60) // 20 Minuten
	if n := f.acted("reassociate"); n < 1 || n > 3 {
		t.Fatalf("%d Neuverbindungen bei totem Link: %v", n, f.cmds)
	}
}
