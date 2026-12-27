package main

import (
	"strings"
	"sync"
	"time"
)

// Durchsagen: Home Assistant (TTS, Türklingel), die Weboberfläche oder eine Taste spielen eine Adresse oder einen
// Signalton über das eigene PCM "afterparty_announce" (an Quellen-Reglern, Klang und Visualizer vorbei). Währenddessen
// senkt afterpartyd alle Quellen um Settings.Sources.DuckDB ab; danach geht die Musik normal weiter.
// Durchsagen laufen nacheinander, höchstens 5 Minuten. Antworten des Sprachassistenten reihen sich ein (Hold): zwei
// Sprachausgaben zugleich gibt es nicht. Das Aktivierungswort unterbricht die laufende Durchsage samt der wartenden
// (Interrupt).

type announceReq struct {
	file   string // eigene WAV-Datei (nur intern: Klang anhören)
	fetch  bool   // afterpartyd lädt die Adresse selbst (ESPHome-API, PlayFetched)
	URL    string `json:"url"`
	Tone   string `json:"tone"`   // chime | bell | beep (statt URL)
	Volume int    `json:"volume"` // % des Reglerbereichs für diese Durchsage, 0 = wie das Gerät
	Name   string `json:"name"`
}

type announcer struct {
	a  *app
	pl *player
	mu sync.Mutex // eine Durchsage (oder Antwort) nach der anderen

	gmu    sync.Mutex
	idle   *sync.Cond // signalisiert active == 0
	gen    uint64     // zählt Unterbrechungen: wartende Durchsagen von vorher entfallen
	active int        // laufende oder wartende Aufträge samt Abschluss (Track)
}

// resInterrupted: Durchsage unterbrochen oder wegen einer Unterbrechung ausgelassen.
const resInterrupted = "interrupted"

func newAnnouncer(a *app, sink string) *announcer {
	an := &announcer{a: a, pl: newPlayer(map[string]string{"": sink})}
	an.idle = sync.NewCond(&an.gmu)
	return an
}

func (an *announcer) generation() uint64 {
	an.gmu.Lock()
	defer an.gmu.Unlock()
	return an.gen
}

// Track zählt f als laufenden Auftrag: Interrupt wartet, bis f fertig ist (z. B. samt Meldung an Home Assistant).
func (an *announcer) Track(f func()) {
	an.gmu.Lock()
	an.active++
	an.gmu.Unlock()
	defer func() {
		an.gmu.Lock()
		an.active--
		an.idle.Broadcast()
		an.gmu.Unlock()
	}()
	f()
}

// Interrupt beendet die laufende Durchsage, wartende von vorher entfallen; wartet (höchstens d), bis alle Aufträge
// abgeschlossen sind. false: es lief keine Durchsage.
func (an *announcer) Interrupt(d time.Duration) bool {
	an.gmu.Lock()
	an.gen++
	busy := an.active > 0
	an.gmu.Unlock()
	if !busy {
		return false
	}
	an.pl.Stop()
	deadline := time.Now().Add(d)
	t := time.AfterFunc(d, func() { an.gmu.Lock(); an.idle.Broadcast(); an.gmu.Unlock() })
	defer t.Stop()
	an.gmu.Lock()
	for an.active > 0 && time.Now().Before(deadline) {
		an.idle.Wait()
	}
	an.gmu.Unlock()
	return true
}

// Hold führt f ohne Durchsage zugleich aus (Antwort des Sprachassistenten).
func (an *announcer) Hold(f func()) {
	an.mu.Lock()
	defer an.mu.Unlock()
	f()
}

var announceTones = map[string][]note{"chime": toneChime, "bell": toneBell, "beep": toneBeep}

func (an *announcer) check(r announceReq) error {
	if r.URL == "" {
		if _, ok := announceTones[r.Tone]; !ok {
			return uiErrorf("address (http/https) or tone (chime, bell, beep) required", "Adresse (http/https) oder Ton (chime, bell, beep) nötig")
		}
		return nil
	}
	if err := checkMediaURL(r.URL); err != nil {
		return err
	}
	return nil
}

// Play startet eine Durchsage im Hintergrund.
func (an *announcer) Play(r announceReq) error {
	if r.file == "" {
		if err := an.check(r); err != nil {
			return err
		}
	}
	gen := an.generation()
	go an.Track(func() { an.seq(gen, []announceReq{r}) })
	return nil
}

// PlayWait spielt die Durchsage und wartet ihr Ende ab; Fehler auch, wenn sie nicht zu Ende spielte.
func (an *announcer) PlayWait(r announceReq) error {
	return an.PlaySeq(r)[0]
}

// PlaySeq spielt mehrere Durchsagen ohne andere Ausgabe dazwischen (Gong, dann Text) und wartet ihr Ende ab; je
// Durchsage ein Fehler, wenn sie nicht zu Ende spielte.
func (an *announcer) PlaySeq(rs ...announceReq) []error {
	gen := an.generation()
	errs := make([]error, len(rs))
	var play []announceReq
	var idx []int
	for i, r := range rs {
		if errs[i] = an.check(r); errs[i] == nil {
			play, idx = append(play, r), append(idx, i)
		}
	}
	var res []string
	an.Track(func() { res = an.seq(gen, play) })
	for j, i := range idx {
		if res[j] != "eos" && rs[i].URL != "" {
			errs[i] = uiErrorf("announcement did not play (%s)", "Durchsage nicht gespielt (%s)", res[j])
		}
	}
	return errs
}

// seq spielt rs nacheinander; nach einer Unterbrechung seit gen entfallen die übrigen.
func (an *announcer) seq(gen uint64, rs []announceReq) []string {
	an.mu.Lock()
	defer an.mu.Unlock()
	res := make([]string, len(rs))
	for i, r := range rs {
		if an.generation() != gen {
			res[i] = resInterrupted
			continue
		}
		res[i] = an.run(r, gen)
		if an.generation() != gen {
			res[i] = resInterrupted
		}
	}
	return res
}

// run spielt eine Durchsage (an.mu gesperrt) und liefert, wie sie endete (LastResult des Players); eine Unterbrechung
// seit gen beendet sie.
func (an *announcer) run(r announceReq, gen uint64) string {
	a := an.a
	name := r.Name
	if name == "" {
		name = map[bool]string{true: r.URL, false: r.Tone}[r.URL != ""]
	}
	logf("Announcement: %s", oneLine(name, 80))
	set := a.st.Snapshot().Sources
	duck, level := set.DuckDB, r.Volume
	if level == 0 {
		level = set.AnnounceVol
	}
	if set.Max > 0 {
		level = min(level, set.Max)
	}
	if a.mix != nil {
		a.mix.Duck(duck)
		a.mix.SetAnnounceLevel(level)
		time.Sleep(150 * time.Millisecond) // Absenkung wirkt, bevor die Durchsage beginnt
	}
	a.src.Update("announce", "playing", map[string]string{"title": name})
	if r.file != "" {
		an.pl.PlayFile("announce", name, r.file, false)
	} else if r.URL != "" && r.fetch {
		an.pl.PlayFetched("announce", name, r.URL)
	} else if r.URL != "" {
		an.pl.PlayURL("announce", name, r.URL)
	} else {
		an.pl.PlayTone("announce", name, announceTones[r.Tone], false)
	}
	deadline := time.Now().Add(5 * time.Minute)
	time.Sleep(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		if k, _, _, _ := an.pl.Info(); k == "" || an.generation() != gen {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	res := an.pl.LastResult()
	an.pl.Stop()
	a.src.Update("announce", "idle", nil)
	if a.mix != nil {
		a.mix.SetAnnounceLevel(0)
		a.mix.Duck(0)
	}
	return res
}

// oneLine: Text für eine Protokollzeile (eine Zeile, höchstens n Zeichen); Durchsagen von Home Assistant tragen oft den
// ganzen Text als Namen.
func oneLine(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return string(r)
}
