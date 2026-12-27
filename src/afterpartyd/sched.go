package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Wecker und Timer. Zeiten gelten in der eingestellten Zeitzone (das Gerät selbst läuft auf Pacific Time).

type alarmRun struct {
	lateMax time.Duration // aus der Zeit vor einem Neustart: höchstens so viel zu spät (0: klingelt immer)
	Alarm
	Started   time.Time
	Ringing   bool
	SnoozedTo time.Time
	fading    bool      // StopAlarm blendet gerade aus
	stream    bool      // spielt einen Stream (Sender oder Adresse)
	streamAt  time.Time // Start des Streams
	fallback  bool      // klingelt mit dem Ersatzton
}

// Wecker-Ersatz: Startet der Stream nicht binnen alarmStreamWait oder endet er, bevor der Wecker gestoppt wurde
// (WLAN weg, Sender tot, Datei zu Ende), klingelt der eingebaute Weckton weiter.
const alarmStreamWait = 15 * time.Second

type scheduler struct {
	app    *app
	vol    *volClaim
	turn   sync.Mutex // Wechsel des Weckers und seiner Lautstärke in einem Schritt; vor mu und vol.mu
	mu     sync.Mutex
	fired  map[string]string // Wecker-ID -> "Datum Uhrzeit" der letzten Auslösung
	run    *alarmRun
	parked []*alarmRun // schlummern, während ein anderer klingelt oder früher dran ist
	tdone  map[string]bool
	theld  map[string]bool // Timer, die auf das Ende eines klingelnden Weckers warten (nur fürs Protokoll)

	// Zustand über einen Neustart (alarm_state.go)
	stateFile    string
	tickFile     string
	lastTickNote time.Time
	saveMu       sync.Mutex
	tlocal       *time.Location

	// Schlummertimer: zu diesem Zeitpunkt leiser werden und alles anhalten
	sleepEnd  time.Time
	sleepBusy bool
}

func newScheduler(a *app) *scheduler {
	return &scheduler{app: a, vol: &volClaim{app: a, file: filepath.Join(filepath.Dir(a.st.path), "alarm-volume.json")}, fired: map[string]string{}, tdone: map[string]bool{}, theld: map[string]bool{},
		stateFile: filepath.Join(filepath.Dir(a.st.path), "alarm-state.json"),
		tickFile:  filepath.Join(runDir, "afterparty", "alarm.tick")}
}

func (s *scheduler) location() *time.Location {
	tz := s.app.st.Snapshot().Timezone
	if s.tlocal != nil && s.tlocal.String() == tz {
		return s.tlocal
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		logf("Time zone %q unknown (%v), using UTC", tz, err)
		loc = time.UTC
	}
	s.tlocal = loc
	return loc
}

func (s *scheduler) Now() time.Time { return s.app.clock().In(s.location()) }

// alarmAt: Zeitpunkt, zu dem ein Wecker mit der Zeit h:m am Tag (y, mo, d) klingelt. Gibt es die Zeit an diesem Tag
// nicht (Umstellung auf Sommerzeit: die Uhr springt etwa von 02:00 auf 03:00), die erste Minute danach (REL-16).
func alarmAt(y int, mo time.Month, d, h, m int, loc *time.Location) time.Time {
	t := time.Date(y, mo, d, h, m, 0, 0, loc)
	if t.Hour() == h && t.Minute() == m {
		return t
	}
	// Go verschiebt die fehlende Zeit um den Sprung nach hinten: zurück bis zum Ende der Lücke
	_, off := t.Zone()
	for i := 0; i < 180; i++ {
		u := t.Add(-time.Minute)
		if _, o := u.Zone(); o != off {
			break
		}
		t = u
	}
	return t
}

// ringMinute: Minute ("15:04"), zu der ein Wecker mit der Zeit hm am Tag von now klingelt (alarmAt)
func ringMinute(hm string, now time.Time) string {
	var h, m int
	if _, err := fmt.Sscanf(hm, "%d:%d", &h, &m); err != nil {
		return hm
	}
	return alarmAt(now.Year(), now.Month(), now.Day(), h, m, now.Location()).Format("15:04")
}

func dayMatch(days []int, wd time.Weekday) bool {
	if len(days) == 0 {
		return true
	}
	for _, d := range days {
		if d == int(wd) {
			return true
		}
	}
	return false
}

func (s *scheduler) Run() {
	t := time.NewTicker(time.Second)
	for range t.C {
		s.tick()
	}
}

// snoozeOver: das Schlummern von r ist vorbei. Viel zu spät (Stromausfall, die Uhr kam erst jetzt) klingelt
// er nicht mehr; wartete er nur auf einen anderen Wecker, schon.
func (s *scheduler) snoozeOver(r *alarmRun, now time.Time) {
	if late := now.Sub(r.SnoozedTo); r.lateMax > 0 && late > r.lateMax {
		logf("Alarm %q: snooze ended %s ago: not rung, too late", r.Name, late.Round(time.Minute))
		s.endRun()
		return
	}
	s.ring(r.Alarm, true)
}

func (s *scheduler) tick() {
	now := s.Now()
	s.noteTick(s.app.clock())
	set := s.app.st.Snapshot()
	key := now.Format("2006-01-02 15:04")
	hm := now.Format("15:04")
	s.mu.Lock()
	run := s.run
	var cur alarmRun
	if run != nil {
		cur = *run
	}
	s.mu.Unlock()

	if run != nil {
		s.checkAlarmStream(run)
		if cur.Ringing && !cur.fading && cur.MaxMins > 0 && s.app.clock().Sub(cur.Started) > time.Duration(cur.MaxMins)*time.Minute {
			logf("Alarm %q: stopped automatically", run.Name)
			s.StopAlarm()
		} else if !cur.Ringing && !cur.SnoozedTo.IsZero() && now.After(cur.SnoozedTo) {
			s.snoozeOver(run, now)
		}
	}
	today := now.Format("2006-01-02")
	for _, a := range set.Alarms {
		if a.SkipDate != "" && a.SkipDate < today { // "einmal aussetzen" ist vorbei
			id := a.ID
			logSave("alarm skip", s.app.st.Update(func(st *Settings) {
				for i := range st.Alarms {
					if st.Alarms[i].ID == id {
						st.Alarms[i].SkipDate = ""
					}
				}
			}))
		}
		if !a.Enabled || ringMinute(a.Time, now) != hm || !s.ringsOn(a, now) {
			continue
		}
		s.mu.Lock()
		already := s.fired[a.ID] == key
		s.fired[a.ID] = key
		s.mu.Unlock()
		if !already {
			s.ring(a, false)
		}
	}
	// Schlummertimer
	s.mu.Lock()
	sleepDue := !s.sleepEnd.IsZero() && !s.app.clock().Before(s.sleepEnd) && !s.sleepBusy
	if sleepDue {
		s.sleepBusy = true
	}
	s.mu.Unlock()
	if sleepDue {
		go s.sleepNow()
	}
	s.tickTimers(set)
}

// tickTimers: abgelaufene Timer klingeln lassen; während ein Wecker klingelt, warten sie (Alarm und Timer teilen einen
// Spieler: der Timer-Ton würde den Wecker beenden). Sie klingeln, sobald der Wecker gestoppt ist oder schlummert.
func (s *scheduler) tickTimers(set Settings) {
	s.mu.Lock()
	alarmRings := s.run != nil && s.run.Ringing
	s.mu.Unlock()
	for _, tm := range set.Timers {
		if !tm.End.After(s.app.clock()) {
			s.mu.Lock()
			if alarmRings {
				if !s.theld[tm.ID] {
					logf("Timer %q finished while an alarm rings: it rings after the alarm", tm.Name)
				}
				s.theld[tm.ID] = true
				s.mu.Unlock()
				continue
			}
			done := s.tdone[tm.ID]
			s.tdone[tm.ID] = true
			s.mu.Unlock()
			if !done {
				s.fireTimer(tm)
			}
		}
	}
}

// takeOver: r ist der aktuelle; ein anderer, der schlummert, wartet und klingelt danach.
func (s *scheduler) takeOver(r *alarmRun, resume bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unparkLocked(r.ID)
	if old := s.run; !resume && old != nil && !old.Ringing && old.ID != r.ID {
		s.parked = append(s.parked, old)
	}
	s.run = r
}

func (s *scheduler) ring(a Alarm, resume bool) {
	logf("Alarm %q ringing", a.Name)
	r := &alarmRun{Alarm: a, Started: s.app.clock(), Ringing: true}
	s.turn.Lock()
	s.takeOver(r, resume)
	switch {
	case a.Volume <= 0: // unverändert: nicht die, auf die gerade ein anderer ausblendet
		s.vol.restore()
	case a.RampSecs > 0 && !resume:
		go s.vol.ramp(s.vol.take(), a.Volume, a.RampSecs)
	default:
		s.vol.set(s.vol.take(), a.Volume)
	}
	s.turn.Unlock()
	s.app.vol.SetMute(false)
	s.app.src.Update("alarm", "playing", map[string]string{"title": a.Name})
	url := ""
	switch {
	case strings.HasPrefix(a.Source, "radio:"):
		idx, _ := strconv.Atoi(strings.TrimPrefix(a.Source, "radio:"))
		set := s.app.st.Snapshot()
		if idx >= 0 && idx < len(set.Radio) {
			url = set.Radio[idx].URL
		}
	case strings.HasPrefix(a.Source, "url:"):
		url = strings.TrimPrefix(a.Source, "url:")
	case a.Source == "briefing":
		if s.app.brief != nil { // das Briefing meldet sein Ende selbst (BriefingDone)
			s.app.brief.StartForAlarm(a.Name)
			url = "-"
		}
	}
	switch url {
	case "-": // Briefing (briefing.go) spielt selbst
	case "":
		s.app.pl.PlayTone("alarm", a.Name, toneAlarm, true)
	default:
		s.mu.Lock()
		r.stream, r.streamAt = true, s.app.clock()
		s.mu.Unlock()
		s.app.pl.PlayURL("alarm", a.Name, url)
	}
	s.app.led.Animate("alarm", true)
	s.app.emit("alarm", map[string]any{"name": a.Name, "state": "ringing"})
	s.saveAlarms()
}

// checkAlarmStream: Ersatzton, wenn der Weck-Stream nicht startet oder vorzeitig endet.
func (s *scheduler) checkAlarmStream(r *alarmRun) {
	s.mu.Lock()
	need := r.Ringing && r.stream && !r.fallback && s.run == r
	at := r.streamAt
	s.mu.Unlock()
	if !need {
		return
	}
	kind, _, state, _ := s.app.pl.Info()
	why := ""
	switch {
	case kind != "alarm":
		why = "stream ended"
	case kind == "alarm" && state != "playing" && s.app.clock().Sub(at) > alarmStreamWait:
		why = "stream does not start"
	}
	if why == "" {
		return
	}
	s.mu.Lock()
	r.fallback = true
	s.mu.Unlock()
	logf("Alarm %q: %s, fallback tone", r.Name, why)
	s.app.pl.PlayTone("alarm", r.Name, toneAlarm, true)
	s.app.emit("alarm", map[string]any{"name": r.Name, "state": "ringing", "fallback": true})
}

// BriefingDone: Das Weck-Briefing ist zu Ende. Mit einem Anschluss-Sender spielt der als Weckton weiter (mit Ersatz),
// sonst ist der Wecker erledigt. Konnte nichts gespielt werden (kein Netz), klingelt der Weckton.
func (s *scheduler) BriefingDone(played bool, thenURL string) {
	s.mu.Lock()
	r := s.run
	ok := r != nil && r.Ringing
	s.mu.Unlock()
	if !ok {
		return
	}
	switch {
	case !played:
		logf("Alarm %q: briefing empty, fallback tone", r.Name)
		s.mu.Lock()
		r.fallback = true
		s.mu.Unlock()
		s.app.pl.PlayTone("alarm", r.Name, toneAlarm, true)
	case thenURL != "":
		s.mu.Lock()
		r.stream, r.streamAt = true, s.app.clock()
		s.mu.Unlock()
		s.app.pl.PlayURL("alarm", r.Name, thenURL)
	default:
		s.stopAlarmNow()
	}
}

func (s *scheduler) endRun() *alarmRun {
	s.turn.Lock()
	s.mu.Lock()
	r := s.run
	s.run = s.nextParkedLocked()
	owns := r != nil && r.Ringing // schlummernd hat er sie schon zurückgegeben
	s.mu.Unlock()
	gen := 0
	if owns {
		gen = s.vol.stop()
	}
	s.turn.Unlock()
	if r == nil {
		return nil
	}
	s.quiet(r)
	if owns {
		s.vol.restoreIf(gen)
	}
	s.saveAlarms()
	return r
}

// quiet: Ton und Licht des Weckers r aus; nicht, wenn inzwischen der nächste klingelt.
func (s *scheduler) quiet(r *alarmRun) {
	s.mu.Lock()
	next := s.run != nil && s.run != r && s.run.Ringing
	s.mu.Unlock()
	if next {
		return
	}
	if s.app.brief != nil {
		s.app.brief.Stop()
	}
	if k, _, _, _ := s.app.pl.Info(); k == "alarm" || k == "briefing" {
		s.app.pl.Stop()
	}
	s.app.led.Off()
	s.app.src.Update("alarm", "idle", nil)
}

// StopAlarm beendet den Wecker; mit "Ausblenden" (FadeOut) wird er vorher über einige Sekunden leiser.
func (s *scheduler) StopAlarm() bool {
	r, gen, fading := s.beginFade()
	if fading { // blendet schon aus
		return true
	}
	if r == nil {
		return s.stopAlarmNow()
	}
	s.saveAlarms() // ein Neustart jetzt: er gilt als gestoppt
	go func() {
		s.vol.fade(gen, r.FadeOut)
		s.mu.Lock()
		still := s.run == r && r.fading // nicht inzwischen beendet, schlummernd oder abgelöst
		s.mu.Unlock()
		if still {
			s.stopAlarmNow()
		}
	}()
	return true
}

// beginFade: Wecker, der jetzt ausblendet, und seine Marke für die Lautstärke (nil: keiner); already: er tut es schon.
func (s *scheduler) beginFade() (r *alarmRun, gen int, already bool) {
	s.turn.Lock()
	defer s.turn.Unlock()
	s.mu.Lock()
	r = s.run
	fade := r != nil && r.Ringing && r.FadeOut > 0
	already = fade && r.fading
	if fade {
		r.fading = true
	}
	s.mu.Unlock()
	if !fade || already {
		return nil, 0, already
	}
	return r, s.vol.take(), false
}

func (s *scheduler) stopAlarmNow() bool {
	r := s.endRun()
	if r != nil {
		s.app.emit("alarm", map[string]any{"name": r.Name, "state": "stopped"})
	}
	return r != nil
}

// Snooze stoppt den Ton und lässt den Wecker nach Snooze-Minuten erneut klingeln.
func (s *scheduler) Snooze() bool {
	s.turn.Lock()
	s.mu.Lock() // erst den Zustand, dann den Ton: sonst hielte die Prüfung das Ende für einen Abbruch
	r := s.run
	if r == nil || !r.Ringing {
		s.mu.Unlock()
		s.turn.Unlock()
		return false
	}
	mins := r.Snooze
	if mins <= 0 {
		mins = 9
	}
	r.Ringing = false
	r.fading = false
	r.fallback = false
	r.SnoozedTo = s.Now().Add(time.Duration(mins) * time.Minute)
	s.parked = append(s.parked, r)
	s.run = s.nextParkedLocked() // der nächste, der wieder klingelt
	s.mu.Unlock()
	gen := s.vol.stop()
	s.turn.Unlock()
	s.quiet(r)
	s.vol.restoreIf(gen)
	s.app.emit("alarm", map[string]any{"name": r.Name, "state": "snoozed"})
	s.saveAlarms()
	return true
}

type alarmState struct {
	Active  bool      `json:"active"`
	Name    string    `json:"name"`
	State   string    `json:"state"` // ringing | snoozed | idle
	SnoozeT time.Time `json:"snoozeUntil,omitempty"`
}

// nextParkedLocked nimmt den schlummernden Wecker heraus, der als nächster klingelt (nil: keiner). mu gehalten.
func (s *scheduler) nextParkedLocked() *alarmRun {
	best := -1
	for i, p := range s.parked {
		if best < 0 || p.SnoozedTo.Before(s.parked[best].SnoozedTo) {
			best = i
		}
	}
	if best < 0 {
		return nil
	}
	p := s.parked[best]
	s.parked = slices.Delete(s.parked, best, best+1)
	return p
}

func (s *scheduler) unparkLocked(id string) {
	s.parked = slices.DeleteFunc(s.parked, func(p *alarmRun) bool { return p.ID == id })
}

// dropParked: ein schlummernder Wecker wurde ausgeschaltet.
func (s *scheduler) dropParked(id string) {
	s.mu.Lock()
	s.unparkLocked(id)
	s.mu.Unlock()
	s.saveAlarms()
}

// runningAlarm: Kennung des Weckers, der klingelt oder schlummert ("": keiner)
func (s *scheduler) runningAlarm() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run == nil {
		return ""
	}
	return s.run.ID
}

func (s *scheduler) State() alarmState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run == nil {
		return alarmState{State: "idle"}
	}
	st := "ringing"
	if !s.run.Ringing {
		st = "snoozed"
	}
	return alarmState{Active: true, Name: s.run.Name, State: st, SnoozeT: s.run.SnoozedTo}
}

// ringsOn: klingelt der Wecker am Tag von t (Wochentag, einmal aussetzen)?
func (s *scheduler) ringsOn(a Alarm, t time.Time) bool {
	if !dayMatch(a.Days, t.Weekday()) {
		return false
	}
	if a.SkipDate != "" && a.SkipDate == t.Format("2006-01-02") {
		return false
	}
	return true
}

// nextOccurrence liefert den nächsten Weckzeitpunkt eines Weckers nach now (Nullwert: keiner in 2 Wochen).
func (s *scheduler) nextOccurrence(a Alarm, now time.Time) time.Time {
	hm := strings.Split(a.Time, ":")
	if len(hm) != 2 {
		return time.Time{}
	}
	h, _ := strconv.Atoi(hm[0])
	m, _ := strconv.Atoi(hm[1])
	for d := 0; d < 15; d++ {
		t := alarmAt(now.Year(), now.Month(), now.Day()+d, h, m, now.Location())
		if t.After(now) && s.ringsOn(a, t) {
			return t
		}
	}
	return time.Time{}
}

// NextAlarm liefert den nächsten Weckzeitpunkt (Nullwert, wenn keiner aktiv ist).
func (s *scheduler) NextAlarm() (time.Time, string) {
	now := s.Now()
	var best time.Time
	var name string
	for _, a := range s.app.st.Snapshot().Alarms {
		if !a.Enabled {
			continue
		}
		if t := s.nextOccurrence(a, now); !t.IsZero() && (best.IsZero() || t.Before(best)) {
			best, name = t, a.Name
		}
	}
	return best, name
}

// SkipNext lässt den nächsten Termin eines Weckers einmal ausfallen (oder hebt das wieder auf).
func (s *scheduler) SkipNext(id string, skip bool) (string, error) {
	now := s.Now()
	var day string
	err := s.app.st.Update(func(st *Settings) {
		for i := range st.Alarms {
			if st.Alarms[i].ID != id {
				continue
			}
			if !skip {
				st.Alarms[i].SkipDate = ""
				return
			}
			a := st.Alarms[i]
			a.SkipDate = ""
			if t := s.nextOccurrence(a, now); !t.IsZero() {
				day = t.Format("2006-01-02")
				st.Alarms[i].SkipDate = day
			}
		}
	})
	if err == nil && skip && day == "" {
		return "", uiErrorf("no next event", "kein nächster Termin")
	}
	s.app.emit("settings", nil)
	return day, err
}

// SunriseProgress: läuft gerade ein Lichtwecker? p = 0 ... 1 bis zur Weckzeit.
func (s *scheduler) SunriseProgress() (float64, bool) {
	now := s.Now()
	s.mu.Lock()
	ringing := s.run != nil
	s.mu.Unlock()
	if ringing {
		return 0, false
	}
	best, ok := 0.0, false
	for _, a := range s.app.st.Snapshot().Alarms {
		if !a.Enabled || a.Sunrise <= 0 {
			continue
		}
		t := s.nextOccurrence(a, now.Add(-time.Second))
		if t.IsZero() {
			continue
		}
		win := time.Duration(a.Sunrise) * time.Minute
		if left := t.Sub(now); left >= 0 && left <= win {
			p := 1 - float64(left)/float64(win)
			if !ok || p > best {
				best, ok = p, true
			}
		}
	}
	return best, ok
}

// ---- Schlummertimer ----

// SetSleep startet den Schlummertimer (Minuten; 0 = aus).
func (s *scheduler) SetSleep(mins int) {
	s.mu.Lock()
	if mins <= 0 {
		s.sleepEnd = time.Time{}
	} else {
		s.sleepEnd = s.app.clock().Add(time.Duration(mins) * time.Minute)
	}
	s.mu.Unlock()
	s.app.emit("sleep", nil)
}

// SleepRemaining: Sekunden bis zum Schlummer-Ende (0 = aus).
func (s *scheduler) SleepRemaining() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sleepEnd.IsZero() {
		return 0
	}
	r := int(s.sleepEnd.Sub(s.app.clock()).Seconds())
	if r < 1 {
		r = 1
	}
	return r
}

// sleepNow: 30 s ausblenden, alles anhalten, alte Lautstärke wiederherstellen (für das nächste Mal). Klingelt ein Wecker
// oder beginnt er währenddessen, gehört ihm die Lautstärke; angehalten wird nur das Übrige.
func (s *scheduler) sleepNow() {
	logf("Sleep timer expired: fading out and stopping")
	if s.State().State == "ringing" {
		s.app.src.StopAll()
	} else {
		gen := s.vol.takeSleep()
		s.vol.fade(gen, 30)
		s.app.src.StopAll()
		time.Sleep(time.Second)
		s.vol.restoreIf(gen)
	}
	s.mu.Lock()
	s.sleepEnd, s.sleepBusy = time.Time{}, false
	s.mu.Unlock()
	s.app.emit("sleep", nil)
}

// ---- Timer ----

// lateTimerGrace: so lange nach seinem Ende klingelt ein Timer, der während eines Neustarts ablief, noch nach.
const lateTimerGrace = 15 * time.Minute

// restartTimers (beim Start): Ein gespeicherter Timer, dessen Ende vorbei ist, hat nie geklingelt (fireTimer nimmt ihn
// beim Klingeln aus der Liste). Bis lateTimerGrace zu spät bleibt er für den ersten Takt; ältere fallen weg und werden
// gemeldet (Protokoll, Ereignis "missed"), statt zur Unzeit zu klingeln.
func (s *scheduler) restartTimers() {
	now := s.app.clock()
	var missed []Timer
	logSave("timer", s.app.st.Update(func(st *Settings) {
		var keep []Timer
		for _, t := range st.Timers {
			late := now.Sub(t.End)
			switch {
			case late <= 0:
				keep = append(keep, t)
			case late <= lateTimerGrace:
				logf("Timer %q ended during a restart (%s ago), ringing late", t.Name, late.Round(time.Second))
				keep = append(keep, t)
			default:
				missed = append(missed, t)
			}
		}
		st.Timers = keep
	}))
	for _, t := range missed {
		logf("Timer %q ended %s ago during a restart: not rung, too late", t.Name, now.Sub(t.End).Round(time.Minute))
		s.app.emit("timer", map[string]any{"name": t.Name, "state": "missed"})
	}
}

func newID() string { return fmt.Sprintf("%x", time.Now().UnixNano()&0xffffffffff) }

func (s *scheduler) AddTimer(name string, secs int) Timer {
	if name == "" {
		name = fmt.Sprintf("%d:%02d", secs/60, secs%60)
	}
	t := Timer{ID: newID(), Name: name, End: s.app.clock().Add(time.Duration(secs) * time.Second), Total: secs}
	logSave("timer", s.app.st.Update(func(st *Settings) { st.Timers = append(st.Timers, t) }))
	s.app.emit("timer", map[string]any{"name": name, "state": "started"})
	return t
}

func (s *scheduler) CancelTimer(id string) {
	logSave("timer", s.app.st.Update(func(st *Settings) {
		var keep []Timer
		for _, t := range st.Timers {
			if t.ID != id && id != "*" {
				keep = append(keep, t)
			}
		}
		st.Timers = keep
	}))
	if k, _, _, _ := s.app.pl.Info(); k == "timer" {
		s.app.pl.Stop()
		s.app.led.Off()
	}
}

func (s *scheduler) fireTimer(t Timer) {
	logf("Timer %q finished", t.Name)
	s.app.pl.PlayTone("timer", t.Name, toneTimer, true)
	s.app.led.Animate("timer", true)
	s.app.emit("timer", map[string]any{"name": t.Name, "state": "finished"})
	// Ton nach 60 s von selbst beenden; Timer aus der Liste nehmen
	go func() {
		time.Sleep(60 * time.Second)
		if k, n, _, _ := s.app.pl.Info(); k == "timer" && n == t.Name {
			s.app.pl.Stop()
			s.app.led.Off()
		}
	}()
	logSave("timer", s.app.st.Update(func(st *Settings) {
		var keep []Timer
		for _, x := range st.Timers {
			if x.ID != t.ID {
				keep = append(keep, x)
			}
		}
		st.Timers = keep
	}))
}

// DismissTimer beendet einen klingelnden Timer.
func (s *scheduler) DismissTimer() bool {
	if k, _, _, _ := s.app.pl.Info(); k == "timer" {
		s.app.pl.Stop()
		s.app.led.Off()
		return true
	}
	return false
}

// checkAlarms vergibt fehlende und doppelte Ids neu und hält Werte in Grenzen; ein ungültiges Aussetz-Datum entfällt.
func checkAlarms(list *[]Alarm) error {
	v, seen := *list, map[string]bool{}
	for i := range v {
		for v[i].ID == "" || seen[v[i].ID] {
			v[i].ID = newID()
		}
		seen[v[i].ID] = true
		if _, err := time.Parse("15:04", v[i].Time); err != nil {
			return uiErrorf("alarm %d: time HH:MM required", "Wecker %d: Uhrzeit HH:MM nötig", i+1)
		}
		v[i].Volume = clamp(v[i].Volume, 0, 100)
		v[i].RampSecs = clamp(v[i].RampSecs, 0, 1800)
		v[i].Snooze = clamp(v[i].Snooze, 0, 60)
		v[i].MaxMins = clamp(v[i].MaxMins, 0, 240)
		v[i].Sunrise = clamp(v[i].Sunrise, 0, 60)
		v[i].FadeOut = clamp(v[i].FadeOut, 0, 120)
		if v[i].SkipDate != "" {
			if _, err := time.Parse("2006-01-02", v[i].SkipDate); err != nil {
				v[i].SkipDate = ""
			}
		}
		if u, ok := strings.CutPrefix(v[i].Source, "url:"); ok && !isMediaURL(u) {
			return uiErrorf("alarm %d: %v", "Wecker %d: %v", i+1, checkMediaURL(u))
		}
	}
	return nil
}
