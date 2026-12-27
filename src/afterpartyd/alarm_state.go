package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Wecker über einen Neustart von afterpartyd: welche Wecker-Minute schon ausgelöst hat und ein klingelnder oder
// schlummernder Wecker stehen in alarm-state.json neben den Einstellungen (geschrieben nur beim Klingeln, Schlummern
// und Stoppen). Der letzte Takt steht in /run (tmpfs, alle paar Sekunden, kein Verschleiß des Flash-Speichers).
// Beim Start (restoreAlarms): ein klingelnder Wecker klingelt weiter, ein schlummernder schlummert weiter, und eine
// Wecker-Minute, die ganz in den Neustart fiel, wird nachgeholt, alles nur bis alarmMakeUp zu spät. Ein gestoppter
// Wecker klingelt in derselben Minute nicht noch einmal.

const alarmMakeUp = 10 * time.Minute

type alarmSaved struct {
	Fired     map[string]string `json:"fired"`
	RunID     string            `json:"runId,omitempty"`
	Started   time.Time         `json:"started,omitzero"`
	Ringing   bool              `json:"ringing,omitempty"`
	SnoozedTo time.Time         `json:"snoozedTo,omitzero"`
	Fading    bool              `json:"fading,omitempty"` // gestoppt, blendete nur noch aus
	Parked    []parkedAlarm     `json:"parked,omitempty"` // weitere schlummernde
}

type parkedAlarm struct {
	ID        string    `json:"id"`
	Started   time.Time `json:"started"`
	SnoozedTo time.Time `json:"snoozedTo"`
}

// saveAlarms schreibt den Zustand (nicht unter s.mu aufrufen).
func (s *scheduler) saveAlarms() {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	sv := alarmSaved{Fired: map[string]string{}}
	for k, v := range s.fired {
		sv.Fired[k] = v
	}
	if r := s.run; r != nil {
		sv.RunID, sv.Started, sv.Ringing, sv.SnoozedTo = r.ID, r.Started, r.Ringing, r.SnoozedTo
		sv.Fading = r.fading
	}
	for _, p := range s.parked {
		sv.Parked = append(sv.Parked, parkedAlarm{p.ID, p.Started, p.SnoozedTo})
	}
	s.mu.Unlock()
	b, _ := json.Marshal(sv)
	if err := writePrivate(s.stateFile, b); err != nil {
		logf("Saving alarm state: %v", err)
	}
}

// noteTick: Zeit des letzten Takts für den nächsten Start (alle 5 s).
func (s *scheduler) noteTick(now time.Time) {
	if now.Sub(s.lastTickNote) < 5*time.Second && !now.Before(s.lastTickNote) {
		return
	}
	s.lastTickNote = now
	os.MkdirAll(filepath.Dir(s.tickFile), 0o700)
	os.WriteFile(s.tickFile, []byte(now.UTC().Format(time.RFC3339)), 0o600)
}

// downSince: seit wann afterpartyd nicht lief: letzter Takt, nach einem Neustart des Geräts dessen Start (minus 2 min)
func (s *scheduler) downSince(now time.Time) time.Time {
	if b, err := os.ReadFile(s.tickFile); err == nil {
		if t, err := time.Parse(time.RFC3339, string(b)); err == nil {
			return t
		}
	}
	if up, ok := readUptime("/proc/uptime"); ok {
		return now.Add(-time.Duration(up)*time.Second - 2*time.Minute)
	}
	return now
}

// restoreAlarms (beim Start, vor dem ersten Takt)
func (s *scheduler) restoreAlarms() {
	defer s.saveAlarms() // legt die Datei auch beim ersten Start an
	b, err := os.ReadFile(s.stateFile)
	if err != nil {
		return // erster Start mit dieser Version: nichts bekannt, nichts nachholen
	}
	var sv alarmSaved
	if err := json.Unmarshal(b, &sv); err != nil {
		logf("Alarm state unreadable (%v): nothing resumed", err)
		return
	}
	s.mu.Lock()
	for k, v := range sv.Fired {
		s.fired[k] = v
	}
	s.mu.Unlock()
	now := s.Now()
	alarms := s.app.st.Snapshot().Alarms
	s.restoreParked(alarms, sv.Parked, now)
	defer s.wakeParked()
	for _, a := range alarms {
		if a.ID == sv.RunID && s.resumeRun(a, sv, now) {
			return
		}
	}
	s.makeUpMissed(alarms, now, s.downSince(s.app.clock()))
}

// restoreParked: weitere schlummernde Wecker, höchstens alarmMakeUp zu spät.
func (s *scheduler) restoreParked(alarms []Alarm, saved []parkedAlarm, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range saved {
		i := slices.IndexFunc(alarms, func(a Alarm) bool { return a.ID == p.ID && a.Enabled })
		if i >= 0 && now.Sub(p.SnoozedTo) <= alarmMakeUp {
			s.parked = append(s.parked, &alarmRun{Alarm: alarms[i], Started: p.Started, SnoozedTo: p.SnoozedTo, lateMax: alarmMakeUp})
		}
	}
}

// wakeParked: läuft sonst keiner, ist der nächste schlummernde der aktuelle.
func (s *scheduler) wakeParked() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run == nil {
		s.run = s.nextParkedLocked()
	}
}

// resumeRun: klingelnden oder schlummernden Wecker fortsetzen; false, wenn es dafür zu spät ist
func (s *scheduler) resumeRun(a Alarm, sv alarmSaved, now time.Time) bool {
	switch {
	case sv.Fading:
		logf("Alarm %q was stopped just before the restart", a.Name)
		return false
	case sv.Ringing && now.Year() < 2025: // die Uhr steht noch auf 1970: entscheiden, wenn sie gestellt ist (snoozeOver)
		s.mu.Lock()
		s.run = &alarmRun{Alarm: a, Started: sv.Started, SnoozedTo: sv.Started,
			lateMax: max(alarmMakeUp, time.Duration(a.MaxMins)*time.Minute)}
		s.mu.Unlock()
	case sv.Ringing:
		limit := max(alarmMakeUp, time.Duration(a.MaxMins)*time.Minute)
		if now.Sub(sv.Started) > limit {
			logf("Alarm %q was ringing before the restart: not resumed, too late", a.Name)
			return false
		}
		logf("Alarm %q was ringing before the restart: ringing again", a.Name)
		s.ring(a, true)
		s.mu.Lock()
		if s.run != nil {
			s.run.Started = sv.Started // die Höchstdauer zählt ab dem ersten Klingeln
		}
		s.mu.Unlock()
	case now.Before(sv.SnoozedTo):
		logf("Alarm %q stays snoozed until %s after the restart", a.Name, sv.SnoozedTo.In(s.location()).Format("15:04"))
		s.mu.Lock()
		s.run = &alarmRun{Alarm: a, Started: sv.Started, SnoozedTo: sv.SnoozedTo, lateMax: alarmMakeUp}
		s.mu.Unlock()
		s.app.emit("alarm", map[string]any{"name": a.Name, "state": "snoozed"})
	case now.Sub(sv.SnoozedTo) <= alarmMakeUp:
		logf("Alarm %q: snooze ended during the restart, ringing now", a.Name)
		s.ring(a, true)
	default:
		logf("Alarm %q: snooze ended %s ago during the restart: not rung, too late", a.Name,
			now.Sub(sv.SnoozedTo).Round(time.Minute))
		return false
	}
	return true
}

// makeUpMissed: eine Wecker-Minute nach downSince, die nicht ausgelöst hat, bis alarmMakeUp zu spät nachholen
func (s *scheduler) makeUpMissed(alarms []Alarm, now, downSince time.Time) {
	for _, a := range alarms {
		occ, ok := s.lastOccurrence(a, now)
		if !ok || !occ.After(downSince) || now.Sub(occ) < time.Minute {
			continue // vor dem Ausfall, oder seine Minute läuft noch (das macht der Takt)
		}
		key := occ.Format("2006-01-02 15:04")
		s.mu.Lock()
		done := s.fired[a.ID] == key
		s.mu.Unlock()
		if done {
			continue
		}
		late := now.Sub(occ).Round(time.Second)
		if late > alarmMakeUp {
			logf("Alarm %q at %s was missed during a restart: not rung, %s too late", a.Name, a.Time, late)
			continue
		}
		logf("Alarm %q at %s was missed during a restart: ringing %s late", a.Name, a.Time, late)
		s.mu.Lock()
		s.fired[a.ID] = key
		s.mu.Unlock()
		s.ring(a, false)
		return
	}
}

// lastOccurrence: die letzte Wecker-Minute vor now (heute oder gestern)
func (s *scheduler) lastOccurrence(a Alarm, now time.Time) (time.Time, bool) {
	hm, err := time.Parse("15:04", a.Time)
	if !a.Enabled || err != nil {
		return time.Time{}, false
	}
	for d := 0; d <= 1; d++ {
		day := now.AddDate(0, 0, -d)
		t := alarmAt(day.Year(), day.Month(), day.Day(), hm.Hour(), hm.Minute(), now.Location())
		if !t.After(now) && s.ringsOn(a, t) {
			return t, true
		}
	}
	return time.Time{}, false
}
