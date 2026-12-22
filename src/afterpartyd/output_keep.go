package main

import (
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Hardware-Ausgabe offen halten: Auf dem Invoke knackt jeder Start der Ausgabe hörbar (I2S-Takt und Verstärker
// fahren an; gemessen mit dem Mikrofon auch bei reiner Stille, unabhängig von der Lautstärke). Die Hersteller-Software
// schließt sie, sobald nichts spielt, also knackte jeder Musikstart. Der Halter öffnet die Ausgabe nie selbst (das
// knackte zu einer beliebigen Zeit, etwa nach einem leisen Neustart in der Nacht), sondern hängt sich an, sobald
// etwas anderes sie geöffnet hat (Startklang, Musik, Durchsage), gibt einen Puffer Stille vor, damit der dmix
// startet, und schreibt dann nichts mehr: aplay wartet auf stdin, die Ausgabe läuft mit Stille weiter, ohne
// Rechenzeit. Endet afterpartyd, schließt stdin und aplay gibt die Ausgabe frei.

type outputKeepSpec struct {
	Status string // Zustand der Hardware-Ausgabe ("closed" / "state: RUNNING ...")
	PCM    string // ALSA-Gerät, über das der Halter einsteigt (der gemeinsame dmix)
	Format string // Format dieses Geräts
	Prime  int    // Bytes Stille zum Start (ein Puffer)
}

type outputKeeper struct {
	spec    *outputKeepSpec
	cmd     func(pcm, format string) *exec.Cmd
	poll    time.Duration
	backoff time.Duration // Pause nach dem Ende eines Halters

	mu    sync.Mutex
	in    io.WriteCloser // stdin des laufenden Halters; nil = keiner
	ended time.Time
}

func newOutputKeeper(s *outputKeepSpec) *outputKeeper {
	return &outputKeeper{spec: s, poll: 250 * time.Millisecond, backoff: 10 * time.Second,
		cmd: func(pcm, format string) *exec.Cmd {
			return exec.Command("aplay", "-q", "-D", pcm, "-f", format, "-r", "48000", "-c", "2", "-t", "raw")
		}}
}

func (k *outputKeeper) holding() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.in != nil
}

// Run prüft alle poll, ob die Ausgabe offen ist, und hängt sich dann an; stop gibt sie frei.
func (k *outputKeeper) Run(stop <-chan struct{}) {
	t := time.NewTicker(k.poll)
	defer t.Stop()
	for {
		select {
		case <-stop:
			k.release()
			return
		case <-t.C:
			if k.due() && outputRunning(k.spec.Status) {
				k.start()
			}
		}
	}
}

// due: kein Halter läuft und die Pause nach dem letzten ist vorbei.
func (k *outputKeeper) due() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.in == nil && time.Since(k.ended) >= k.backoff
}

func outputRunning(status string) bool {
	b, err := os.ReadFile(status)
	return err == nil && strings.HasPrefix(string(b), "state: RUNNING")
}

func (k *outputKeeper) start() {
	c := k.cmd(k.spec.PCM, k.spec.Format)
	in, err := c.StdinPipe()
	if err == nil {
		err = c.Start()
	}
	if err != nil {
		logf("Audio output keeper: %v", err)
		k.mu.Lock()
		k.ended = time.Now()
		k.mu.Unlock()
		return
	}
	k.mu.Lock()
	k.in = in
	k.mu.Unlock()
	go in.Write(make([]byte, k.spec.Prime))
	logf("Audio output: kept open after first use (no click on the next start)")
	go func() {
		err := c.Wait()
		k.mu.Lock()
		if k.in == in {
			k.in, k.ended = nil, time.Now()
			logf("Audio output keeper ended: %v", err)
		}
		k.mu.Unlock()
	}()
}

func (k *outputKeeper) release() {
	k.mu.Lock()
	in := k.in
	k.in = nil
	k.mu.Unlock()
	if in != nil {
		in.Close()
	}
}
