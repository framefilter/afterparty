package main

// The speaker's log in Home Assistant's log: "Subscribe to logs from the device" in the options of the ESPHome
// integration (off by default). Sent are new lines of all services (logs.go), cleaned like the diagnostics package.
// Home Assistant names the detail it wants after the log level of the integration: by default only warnings and errors.

import (
	"regexp"
	"strings"
	"time"

	"afterparty/esphomeapi"
)

const (
	espLogError = 1 // levels of the ESPHome API
	espLogWarn  = 2
	espLogInfo  = 3

	espLogLine   = 1000 // bytes of one line
	espLogPerMin = 120  // more lines in one minute are left out
	espLogRead   = 8000 // bytes of a line that are looked at; well above espLogLine, so a value cut in two is never sent
	espLogMACs   = 100  // hardware addresses remembered from one minute to the next (others can write some into the log)
)

var (
	logTime  = regexp.MustCompile(`^\d{4}[/-]\d\d[/-]\d\d[ T]\d\d:\d\d:\d\dZ? `) // Home Assistant adds its own
	logBad   = regexp.MustCompile(`\b(?:ERROR|FEHLER|FATAL)\b|\bpanic\b`)
	logWorry = regexp.MustCompile(`(?i)\b(?:warn(?:ing)?|errors?|failed|fails|failing|can ?not|could not|refused|timeout|timed out|hung|keeps dying|no scheduler tick|without stable uptime|restoring the previous version|no sign of life)\b`)
)

// logCalm: lines a healthy speaker writes too, found in the logs of speakers in use. In this order: progress of the
// player's clock ("error" is a measurement), what the old kernel cannot do for Bluetooth LE, browsers that do not know the
// speaker's own certificate, the end of a recording, others' broken mDNS packets, a missing picture for UPnP.
var logCalm = regexp.MustCompile(`^Sync #\d+|Failed to reset Adv Monitors: Unknown Command|Failed to load LTKs for hci\d+: Timeout|` +
	`Load Connection Parameters failed: Unknown Command|TLS handshake error from |arecord: .*Interrupted system call|` +
	`libmdns.*(?:truncated packet|Failed to register IPv6)|Could not stat '[^']*\.png'`)

func espLogLevel(line string) uint32 {
	switch {
	case logCalm.MatchString(line):
		return espLogInfo
	case logBad.MatchString(line):
		return espLogError
	case logWorry.MatchString(line) || xrunRe.MatchString(line):
		return espLogWarn
	}
	return espLogInfo
}

// espLineLevel: the kernel's log holds only what is out of the ordinary (kernlog.go), so that is a warning at least.
func espLineLevel(service, line string) uint32 {
	if lv := espLogLevel(line); service != kernelService || lv < espLogWarn {
		return lv
	}
	return espLogWarn
}

// logCleaner removes what the diagnostics package removes too.
func (s *esphomeSvc) logCleaner() *diagCleaner {
	set := s.a.st.Redacted()
	c := newDiagCleaner((&webServer{app: s.a}).diagWords(statusResp{Wifi: orZero(s.a.wifiFn)}, set))
	c.tts = ttsPattern(set.Briefing.TTSURL)
	return c
}

// subscribeLogs starts, changes or (level 0) ends the log for one connection.
func (s *esphomeSvc) subscribeLogs(c *esphomeapi.Conn, level uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if stop := s.logs[c]; stop != nil {
		close(stop)
		delete(s.logs, c)
	}
	if level == 0 || s.a.logs == nil {
		return
	}
	if s.logs == nil {
		s.logs = map[*esphomeapi.Conn]chan struct{}{}
	}
	stop := make(chan struct{})
	s.logs[c] = stop
	lines, unsubscribe := s.a.logs.subscribe()
	if !s.earlier { // what the kernel said before Home Assistant was back, possibly why afterpartyd had to start again
		s.earlier = true
		for _, l := range s.a.logs.Recent(kernelService, cap(lines)/2) {
			select {
			case lines <- l:
			default:
			}
		}
	}
	go func() {
		defer unsubscribe()
		s.sendLogs(c, level, lines, stop)
	}()
}

func (s *esphomeSvc) sendLogs(c *esphomeapi.Conn, level uint32, lines <-chan logLine, stop <-chan struct{}) {
	var clean *diagCleaner
	var minute time.Time
	sent := 0
	for {
		var l logLine
		select {
		case <-stop:
			return
		case l = <-lines:
		}
		if len(l.Text) > espLogRead {
			l.Text = l.Text[:espLogRead]
		}
		text := logTime.ReplaceAllString(pairingTokenRE.ReplaceAllString(l.Text, "SP:"+removed), "")
		lv := espLineLevel(l.Service, text)
		if lv > level {
			continue
		}
		if time.Since(minute) > time.Minute { // names and links may have changed, too
			next := s.logCleaner()
			if clean != nil && len(clean.macs) < espLogMACs {
				next.macs = clean.macs // the same letter for the same address
			}
			clean, minute, sent = next, time.Now(), 0
		}
		if sent++; sent > espLogPerMin+1 {
			continue
		}
		m := &esphomeapi.SubscribeLogsResponse{Level: lv, Message: espLogText(l.Service + ": " + clean.text(text))}
		if sent > espLogPerMin {
			m = &esphomeapi.SubscribeLogsResponse{Level: espLogWarn, Message: "log: too many lines, the rest of this minute is left out"}
		}
		if c.Send(m) != nil {
			return
		}
	}
}

// espLogText: valid text without control characters (some of it comes from the network), cut to espLogLine.
func espLogText(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r >= 0x7f && r < 0xa0 {
			return ' '
		}
		return r
	}, s)
	if len(s) > espLogLine {
		s = s[:espLogLine] + "..."
	}
	return strings.ToValidUTF8(s, "")
}
