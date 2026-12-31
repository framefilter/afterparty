package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Diagnostics package for bug reports (tar.gz): status, settings, config, logs (the last 256 KiB each), dmesg, firewall,
// processes, memory. It gets attached to public issues. What helps to find a fault stays, addresses in the home network
// too; what never does is removed: passwords and keys, the location, the briefing's own texts and links, the Wi-Fi name,
// hardware addresses (they can be looked up on a map), what was said, the text of announcements.

const (
	removed  = "(removed)"
	diagTail = 256 << 10 // of each log
)

var (
	secretKeys = regexp.MustCompile(`(?m)^([\s#]*(?:export\s+)?(?:ACME_[A-Z_]*|UPDATE_PUBKEY|[A-Z_]*(?:PASS|SECRET|TOKEN|KEY)[A-Z_]*)=).*$`)
	diagMAC    = regexp.MustCompile(`(?i)[0-9a-f]{2}(?:[:_-][0-9a-f]{2}){5}\b`)
	diagSaid   = regexp.MustCompile(`(?m)(Announcement: ).*$`)
	diagUser   = regexp.MustCompile(`(Authenticated as )\S.*`)                     // librespot: the Spotify user name
	diagNamed  = regexp.MustCompile(`((?:Timer|Alarm|API key) )"(?:[^"\\]|\\.)*"`) // a timer is often named by voice
	diagMail   = regexp.MustCompile(`[\w.+-]+@[\w-]+\.[A-Za-z][\w.-]*`)
	// btagent: names of paired phones and speakers, also of ones removed since
	diagBT     = regexp.MustCompile(`(?m)((?:Paired with|Connected to) ).*( \(\(?[^()]*\)?\))$|(Output speaker ).*( disconnected)|((?:pairing with|connecting to) ).*?(: .*)$`)
	diagSSHKey = regexp.MustCompile(`(SSH key \S+ )\([^)]*\)`)                     // its comment is mostly name@computer
	diagSSID   = regexp.MustCompile(`(?i)((?:^|[^b])ssid[=: ]+)("[^"]*"|'[^']*')`) // also of an earlier Wi-Fi
	diagQuery  = regexp.MustCompile(`(https?://[^\s"'<>?#]+[?#])[^\s"'<>]*`)
	diagLink   = regexp.MustCompile(`https?://[^\s"'<>?#]+`)
	diagLogin  = regexp.MustCompile(`(://)[^/?#\s"]*@`)
	diagSecret = regexp.MustCompile(`(?i)((?:[\w-]*(?:token|credential|secret|passw|blob|api_?key)[\w-]*|authorization)"?\s*[:=]\s*(?:bearer )?)("(?:[^"\\]|\\.)*"|[^\s,}]+)`)
	// Briefing: links that are no longer in the settings, and what a service answered (it may repeat the text)
	diagBrief  = regexp.MustCompile(`(?m)(Briefing.*?(?:https?|webcal)://[^/\s"]+/)[^\s"]*`)
	diagAnswer = regexp.MustCompile(`(?m)(Briefing (?:ha|speech): .*?\b[1-5]\d\d\b).*$`)
)

// diagCleaner removes private values from a text; the same hardware address gets the same number everywhere, so that a
// change of access point stays visible.
type diagCleaner struct {
	zone  string            // domain above the name of this speaker
	tts   *regexp.Regexp    // address of the text-to-speech service, with whatever text was filled in; nil: none
	long  *strings.Replacer // links, domain, own addresses without colons: removed wherever they stand
	names []*regexp.Regexp  // Wi-Fi and headphones: may be an everyday word, so only as a whole word and never in JSON
	macs  map[string]string
}

func newDiagCleaner(long, names []string) *diagCleaner {
	c := &diagCleaner{macs: map[string]string{}}
	var l []string
	sort.SliceStable(long, func(i, j int) bool { return len(long[i]) > len(long[j]) }) // a whole link before its host
	for _, w := range long {
		if len(w) > 5 {
			l = append(l, w, removed)
		}
	}
	c.long = strings.NewReplacer(l...)
	for _, w := range names {
		if len(w) > 2 {
			c.names = append(c.names, regexp.MustCompile(`(^|[^\pL\pN_])`+regexp.QuoteMeta(w)+`($|[^\pL\pN_])`))
		}
	}
	return c
}

func (c *diagCleaner) json(v any) []byte {
	b, _ := json.MarshalIndent(v, "", "  ")
	return []byte(c.values(string(b)))
}

func (c *diagCleaner) text(s string) string {
	s = strings.ReplaceAll(s, `\/`, "/") // links in messages of Cast apps
	s = c.values(s)                      // whole links first: a pattern below could cut one apart, and the rest would stay
	for _, n := range c.names {
		s = n.ReplaceAllString(n.ReplaceAllString(s, "${1}"+removed+"${2}"), "${1}"+removed+"${2}") // twice: neighbors share a space
	}
	s = diagSaid.ReplaceAllString(s, "${1}"+removed)
	s = diagNamed.ReplaceAllString(s, "${1}"+removed)
	s = diagUser.ReplaceAllString(s, "${1}"+removed)
	s = diagSSID.ReplaceAllString(s, "${1}"+removed)
	s = diagBT.ReplaceAllString(s, "${1}${3}${5}"+removed+"${2}${4}${6}")
	s = diagSecret.ReplaceAllString(s, "${1}"+removed)
	s = diagBrief.ReplaceAllString(s, "${1}"+removed)
	s = diagAnswer.ReplaceAllString(s, "${1}")
	s = diagMail.ReplaceAllString(s, removed)
	s = diagSSHKey.ReplaceAllString(s, "${1}"+removed)
	return s
}

// values: rules that keep JSON valid.
func (c *diagCleaner) values(s string) string {
	s = pairingTokenRE.ReplaceAllString(s, "SP:"+removed) // the logs are cleaned when written; this is the second look
	s = diagLogin.ReplaceAllString(s, "${1}")
	if c.tts != nil {
		s = c.tts.ReplaceAllString(s, removed)
	}
	s = c.long.Replace(s)
	s = diagQuery.ReplaceAllString(s, "${1}"+removed)
	s = diagLink.ReplaceAllStringFunc(s, linkWithoutKeys)
	if c.zone != "" { // last: the patterns above need whole names
		s = strings.ReplaceAll(s, c.zone, removed)
	}
	return diagMAC.ReplaceAllStringFunc(s, func(m string) string {
		k := strings.NewReplacer("-", ":", "_", ":").Replace(strings.ToLower(m))
		if c.macs[k] == "" {
			c.macs[k] = "(address " + string(rune('A'+len(c.macs)%26)) + strings.Repeat("'", len(c.macs)/26) + ")"
		}
		return c.macs[k]
	})
}

// linkWithoutKeys: paid and private streams have a key in the path. A part that looks like one goes, the rest tells which
// station it is. GitHub's addresses name versions only.
func linkWithoutKeys(link string) string {
	parts := strings.Split(link, "/")
	if parts[2] == "github.com" || parts[2] == "api.github.com" {
		return link
	}
	for i := 3; i < len(parts); i++ {
		if len(parts[i]) >= 10 && strings.ContainsAny(parts[i], "0123456789") || len(parts[i]) > 40 {
			parts[i] = removed
		}
	}
	return strings.Join(parts, "/")
}

// parentZone: "speaker.example.org" -> "example.org": certificate errors name only the zone.
func parentZone(domain string) string {
	if _, zone, _ := strings.Cut(domain, "."); strings.Contains(zone, ".") {
		return zone
	}
	return ""
}

// ownAddresses: hardware addresses of the speaker without colons, as Cast and the setup network write them.
func ownAddresses() (l []string) {
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if h := strings.ReplaceAll(i.HardwareAddr.String(), ":", ""); len(h) == 12 && h != "000000000000" {
			l = append(l, h, strings.ToUpper(h))
		}
	}
	return l
}

// linkForms: a link as it may stand in a log: calendars are given as webcal:// and fetched over https://.
func linkForms(link string) string {
	if _, rest, ok := strings.Cut(diagLogin.ReplaceAllString(link, "${1}"), "://"); ok {
		return rest
	}
	return link
}

// ttsPattern matches the address of the text-to-speech service up to its first placeholder and all that follows.
func ttsPattern(link string) *regexp.Regexp {
	fixed, _, _ := strings.Cut(linkForms(link), "{")
	if len(fixed) < 4 {
		return nil
	}
	return regexp.MustCompile(regexp.QuoteMeta(fixed) + `[^\s"'<>]*`)
}

// publicHost: the host of a link that is reachable from the internet (Home Assistant under a name of one's own), else "".
func publicHost(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	h := u.Hostname()
	if ip := net.ParseIP(h); ip != nil {
		if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			return ""
		}
		return h
	}
	for _, home := range []string{".local", ".lan", ".home", ".internal", ".home.arpa", ".fritz.box"} {
		if strings.HasSuffix(h, home) {
			return ""
		}
	}
	if !strings.Contains(h, ".") {
		return ""
	}
	return h
}

// diagSettings: settings for the package. Which parts of the briefing are on stays.
func diagSettings(s Settings) Settings {
	b := &s.Briefing
	b.Place, b.Lat, b.Lon = "", 0, 0
	if b.TTSURL != "" {
		b.TTSURL = removed
	}
	if s.Output.Name != "" {
		s.Output.Name = removed
	}
	for i := range b.Items {
		b.Items[i].Name, b.Items[i].URL, b.Items[i].Text = "", "", ""
	}
	s.Timers = append([]Timer(nil), s.Timers...) // named by voice, like the alarms
	for i := range s.Timers {
		s.Timers[i].Name = hidden(s.Timers[i].Name)
	}
	s.Alarms = append([]Alarm(nil), s.Alarms...)
	for i := range s.Alarms {
		s.Alarms[i].Name = hidden(s.Alarms[i].Name)
	}
	return s
}

func hidden(name string) string {
	if name == "" {
		return ""
	}
	return removed
}

func diagStatus(s statusResp, c *diagCleaner) statusResp {
	if s.Wifi.SSID != "" {
		s.Wifi.SSID = removed
	}
	if s.HTTPS.Domain != "" {
		s.HTTPS.Domain = removed
	}
	if strings.HasPrefix(s.Output.ID, "bt:") {
		s.Output.Name = removed
	}
	s.Wifi.LastAction, s.Wifi.LastActionEn = c.text(s.Wifi.LastAction), c.text(s.Wifi.LastActionEn)
	s.Wifi.Log, s.Wifi.LogEn = c.lines(s.Wifi.Log), c.lines(s.Wifi.LogEn)
	src := append([]sourceInfo(nil), s.Sources...)
	for i := range src {
		if src[i].Name == "announce" {
			src[i].Title = ""
		}
	}
	s.Sources = src
	if s.Player["kind"] == "announce" {
		s.Player = map[string]any{"kind": "announce", "state": s.Player["state"]}
	}
	s.Timers = append([]timerView(nil), s.Timers...)
	for i := range s.Timers {
		s.Timers[i].Name = hidden(s.Timers[i].Name)
	}
	s.Alarm.Name, s.NextName = hidden(s.Alarm.Name), hidden(s.NextName)
	if s.Voice.LastHeard != "" {
		s.Voice.LastHeard = removed
	}
	if s.Voice.LastAnswer != "" {
		s.Voice.LastAnswer = removed
	}
	return s
}

func (c *diagCleaner) lines(in []string) []string {
	out := make([]string, len(in))
	for i, l := range in {
		out[i] = c.text(l)
	}
	return out
}

// diagWords: the private values of this speaker (newDiagCleaner).
func (w *webServer) diagWords(st statusResp, set Settings) (long, names []string) {
	long = append(ownAddresses(), w.app.cfg.Get("ACME_DOMAIN", ""), w.app.cfg.Get("ACME_DNS_ALIAS", ""), publicHost(set.HA.URL))
	for _, it := range set.Briefing.Items {
		long = append(long, linkForms(it.URL))
	}
	names = []string{st.Wifi.SSID, set.Output.Name}
	for _, it := range set.Briefing.Items {
		if it.Type == "calendar" {
			names = append(names, it.Name)
		}
	}
	if w.app.out != nil {
		for _, o := range w.app.out.List().Outputs {
			if o.Kind == "bluetooth" {
				names = append(names, o.Name)
			}
		}
	}
	return long, names
}

func (w *webServer) writeDiag(out io.Writer) error {
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	st, set := w.status(), w.app.st.Redacted()
	c := newDiagCleaner(w.diagWords(st, set))
	c.tts, c.zone = ttsPattern(set.Briefing.TTSURL), parentZone(w.app.cfg.Get("ACME_DOMAIN", ""))
	add := func(name string, b []byte) { tarFile(tw, name, []byte(c.text(string(b))), 0o644) }
	tarFile(tw, "status.json", c.json(diagStatus(st, c)), 0o644)
	tarFile(tw, "afterpartyd.json", c.json(diagSettings(set)), 0o644)
	if b, err := os.ReadFile(w.app.cfg.path); err == nil {
		add("config", secretKeys.ReplaceAll(b, []byte(`${1}"`+removed+`"`)))
	}
	add("VERSION", []byte(currentVersion()+"\n"))
	logs, _ := filepath.Glob(filepath.Join(logDir, "*.log*"))
	for _, l := range append(logs, hookLog) {
		if b, err := readTail(l, diagTail); err == nil {
			if len(b) == diagTail { // cut off at the start: without its beginning no rule would know the first line
				_, b, _ = bytes.Cut(b, []byte("\n"))
			}
			add("log/"+filepath.Base(l), b)
		}
	}
	for name, cmd := range map[string][]string{
		"dmesg.txt": {"dmesg"}, "iptables.txt": {"iptables", "-S"}, "ps.txt": {"ps"}, "df.txt": {"df"},
		"amixer.txt": {"amixer", "-c", "0", "contents"}, "free.txt": {"free"},
	} {
		if b, err := exec.Command(cmd[0], cmd[1:]...).CombinedOutput(); err == nil || len(b) > 0 {
			add("system/"+name, b)
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}
