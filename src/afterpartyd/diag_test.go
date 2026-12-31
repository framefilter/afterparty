package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The diagnostics package goes into public issues: nothing private in any of its files, and still what a fault needs.
func TestDiagPackage(t *testing.T) {
	ta := newTestApp(t, "2026-12-27 12:00:00")
	oldL, oldH := logDir, hookLog
	logDir = t.TempDir()
	hookLog = filepath.Join(logDir, "hook-main")
	t.Cleanup(func() { logDir, hookLog = oldL, oldH })
	ta.cfg.Set(map[string]string{"ACME_DOMAIN": "speaker.home.example.net", "AIRPLAY_PASSWORD": "geheim1", "FIREWALL_FROM": "22=192.0.2.0/24"})
	ta.wifiFn = func() wifiStatus { return wifiStatus{SSID: "Example & Net", BSSID: "02:00:00:aa:bb:01", RSSI: -61} }
	ta.st.S.HA.Token, ta.st.S.HA.URL = "geheim2", "https://ha-robin.example.org:8123"
	ta.st.S.Alarms = []Alarm{{Name: "Wake Mia", Time: "06:30"}}
	ta.st.S.Timers = []Timer{{ID: "1", Name: "Pills for Mia", End: ta.clock().Add(time.Hour), Total: 3600}}
	ta.st.S.Radio = []Preset{{Name: "Paid", URL: "https://listen.example.com/s/abc123def456ghi/high"}}
	b := &ta.st.S.Briefing
	b.TTSURL = "https://speech.example.org/k-abc/say?t={text}"
	ta.st.S.Output = OutputSettings{ID: "bt:02:00:00:AA:BB:03", Name: "Robin's headphones"}
	b.Place, b.Lat, b.Lon = "Exampletown", 12.3456, 65.4321
	b.Items = []BriefItem{{Type: "calendar", On: true, Name: "Family", URL: "webcal://cal.example.org/private-abc/basic.ics"}}
	ta.src.Update("announce", "playing", map[string]string{"title": "Secret dinner"})
	os.WriteFile(filepath.Join(logDir, "afterpartyd.log"), []byte(strings.Join([]string{
		"2026/12/27 11:00:00 Announcement: The key is under the mat",
		"2026/12/27 11:00:01 Wi-Fi: poor at 02:00:00:AA:BB:01 (loss, -80 dBm) in Example & Net",
		"2026/12/27 11:00:02 Briefing: https://cal.example.org/private-abc/basic.ics: 404",
		"2026/12/27 11:00:03 Web radio https://user:pw@radio.example.org/live.mp3?token=geheim3: 503",
		"2026/12/27 11:00:04 bluetooth dev_02_00_00_AA_BB_02 from 192.0.2.10",
		"[2026-12-27T11:00:05Z INFO librespot_core::session] Authenticated as 'listener77' !",
		"2026/12/27 11:00:06 https://speaker.home.example.net: certificate for *.home.example.net: certificate failed; connected to Robin's headphones",
		"2026/12/27 11:00:07 SSH key SHA256:abc (robin@laptop) added; wpa: SSID 'Old Net' gone",
		"2026/12/27 11:00:08 Paired with Mika's phone (02:00:00:AA:BB:04)",
		"2026/12/27 11:00:09 Output speaker Mika's (old) box disconnected: reconnecting",
		"2026/12/27 11:00:10 https://speech.example.org/k-abc/say?t=dear%20diary: 500",
		"gst uri=speech.example.org/k-abc/say?t=dear+diary",
		"I sendspin.client: Role artwork@v1 left; mail robin@example.org",
	}, "\n")+"\n"), 0o600)

	var out bytes.Buffer
	if err := (&webServer{app: ta.app}).writeDiag(&out); err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(&out)
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	files := map[string][]byte{}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if err != nil {
			break
		}
		if strings.HasPrefix(h.Name, "system/") { // of the computer that runs the test
			continue
		}
		b, _ := io.ReadAll(tr)
		files[h.Name] = b
		all.WriteString("== " + h.Name + "\n" + string(b))
	}
	s := all.String()
	for _, f := range []string{"status.json", "afterpartyd.json"} {
		if !json.Valid(files[f]) {
			t.Errorf("%s is not valid JSON", f)
		}
	}
	for _, no := range []string{"geheim", "speaker.home", "home.example", "Example & Net", `Example \u0026 Net`, "Exampletown", "12.3456", "65.4321",
		"Family", "Mia", "abc123def456ghi", "Secret dinner", "private-abc", "k-abc", "listener77", "Mika", "diary", "ha-robin", "Robin", "robin@", "Old Net", "under the mat", "user:pw", "00:00:aa", "00:00:AA", "00_00_AA"} {
		if strings.Contains(s, no) {
			t.Errorf("in the package: %q", no)
		}
	}
	for _, yes := range []string{"192.0.2.0/24", "192.0.2.10", "06:30", `"calendar"`, "https://radio.example.org/live.mp3", "https://listen.example.com/s/(removed)/high", "503", "-61",
		"poor at (address ", "dev_(address ", "certificate failed", "SHA256:abc", "Paired with (removed) ((address ", "disconnected: reconnecting", "artwork@v1", "== afterpartyd.json", "== status.json", "== config"} {
		if !strings.Contains(s, yes) {
			t.Errorf("missing in the package: %q", yes)
		}
	}
	if t.Failed() {
		t.Log(s[:min(len(s), 6000)])
	}
}

// A Wi-Fi named like an everyday word neither breaks the JSON files nor words that contain it.
func TestDiagCommonWifiName(t *testing.T) {
	c := newDiagCleaner([]string{"0200000000aa"}, []string{"true"})
	if got := string(c.json(map[string]bool{"on": true})); !json.Valid([]byte(got)) || !strings.Contains(got, "true") {
		t.Fatal(got)
	}
	if got := c.text("true true untrue id=0200000000aa x_true"); got != "(removed) (removed) untrue id=(removed) x_true" {
		t.Fatal(got)
	}
	if got := string(secretKeys.ReplaceAll([]byte("# WEB_PASSWORD=\"a\"\n  X_TOKEN=b\nSSH=\"on\"\nexport A_KEY=c\n"), []byte("${1}-"))); got != "# WEB_PASSWORD=-\n  X_TOKEN=-\nSSH=\"on\"\nexport A_KEY=-\n" {
		t.Fatal(got)
	}
}

func TestPublicHost(t *testing.T) {
	for link, want := range map[string]string{"http://homeassistant.local:8123": "", "http://10.0.0.2:8123": "", "http://ha:8123": "",
		"": "", "https://ha.example.org/": "ha.example.org", "http://ha.fritz.box": ""} {
		if got := publicHost(link); got != want {
			t.Errorf("%q: %q", link, got)
		}
	}
}

// Rules must not get in each other's way: links with a login, a calendar on the same host as Home Assistant, a mail
// address inside a link.
func TestDiagRuleOrder(t *testing.T) {
	ta := newTestApp(t, "2026-12-27 12:00:00")
	ta.st.S.HA.URL = "https://home.example.org"
	b := &ta.st.S.Briefing
	b.TTSURL = "https://me:pw@speech.example.org/k-abc/{text}"
	b.Items = []BriefItem{{Type: "calendar", URL: "https://me:pw@home.example.org/cal/robin@example.org/private-abc.ics"}}
	w := &webServer{app: ta.app}
	c := newDiagCleaner(w.diagWords(statusResp{}, ta.st.Redacted()))
	c.tts = ttsPattern(b.TTSURL)
	got := c.text("a https://me:pw@home.example.org/cal/robin@example.org/private-abc.ics: 404\n" +
		"b https://speech.example.org/k-abc/dear%20diary: 500\nc https://me:pw@speech.example.org/k-abc/hello: 500")
	if want := "a https://(removed): 404\nb https://(removed) 500\nc https://(removed) 500"; got != want {
		t.Fatal(got)
	}
}

// The first line of a log that is cut off has lost its beginning: it is left out.
func TestDiagCutLog(t *testing.T) {
	ta := newTestApp(t, "2026-12-27 12:00:00")
	oldL, oldH := logDir, hookLog
	logDir, hookLog = t.TempDir(), "/nonexistent"
	t.Cleanup(func() { logDir, hookLog = oldL, oldH })
	line := "2026/12/27 11:00:00 Announcement: " + strings.Repeat("secret ", 40) + "\n"
	tail := strings.Repeat("2026/12/27 11:00:01 all well\n", (diagTail-100)/29)
	os.WriteFile(filepath.Join(logDir, "a.log"), []byte(line+tail), 0o600)
	var out bytes.Buffer
	if err := (&webServer{app: ta.app}).writeDiag(&out); err != nil {
		t.Fatal(err)
	}
	gz, _ := gzip.NewReader(&out)
	all, _ := io.ReadAll(gz)
	if bytes.Contains(all, []byte("secret")) || !bytes.Contains(all, []byte("all well")) {
		t.Fatal("cut line in the package, or the log is missing")
	}
}

// Secrets that are in no setting (any more), and lines that must stay as they are.
func TestDiagPatterns(t *testing.T) {
	c := newDiagCleaner(nil, nil)
	for in, want := range map[string]string{
		`Briefing calendar: Get "https://cal.example.org/private-old/a.ics": timeout`:   `Briefing calendar: Get "https://cal.example.org/(removed)": timeout`,
		`Briefing ha: ha.example.org: 400 Bad Request: {"message":"dear diary"}`:        `Briefing ha: ha.example.org: 400`,
		`radio http://me:p@ss'w@radio.example.org/a.mp3: 503`:                           `radio http://radio.example.org/a.mp3: 503`,
		`media: unknown {"type":"LOAD","customData":{"accessToken":"a\"b","volume":3}}`: `media: unknown {"type":"LOAD","customData":{"accessToken":(removed),"volume":3}}`,
		`Bluetooth output: pairing with Mika's old box: timeout`:                        `Bluetooth output: pairing with (removed): timeout`,
		`Bluetooth output: connecting to Mika's: box: refused`:                          `Bluetooth output: connecting to (removed): box: refused`,
		`{"contentId":"https:\/\/a.example.org\/x?sig=abc"}`:                            `{"contentId":"https://a.example.org/x?(removed)"}`,
		"pair with SP:" + strings.Repeat("AB12", 9) + " now":                            `pair with SP:(removed) now`,
		`Authorization: Bearer abc123`:                                                  `Authorization: Bearer (removed)`,
		`token handed over, player ready; pass --allow-unpaired`:                        `token handed over, player ready; pass --allow-unpaired`,
	} {
		if got := c.text(in); got != want {
			t.Errorf("%s\n got %s", in, got)
		}
	}
}
