package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// keepSetup: Zustandsdatei der Ausgabe (wie /proc/asound/.../status) und ein Ersatz für aplay, der alles von stdin
// in eine Datei schreibt und erst bei EOF endet; zählt die Starts.
func keepSetup(t *testing.T, script string) (*outputKeeper, string, string, *atomic.Int32) {
	dir := t.TempDir()
	status, out := filepath.Join(dir, "status"), filepath.Join(dir, "out")
	os.WriteFile(status, []byte("closed\n"), 0o644)
	starts := new(atomic.Int32)
	k := newOutputKeeper(&outputKeepSpec{Status: status, PCM: "test_sink", Format: "S32_LE", Prime: 4096 * 8})
	k.poll, k.backoff = 20*time.Millisecond, 200*time.Millisecond
	k.cmd = func(pcm, format string) *exec.Cmd {
		starts.Add(1)
		return exec.Command("sh", "-c", script, "keep", out)
	}
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop); time.Sleep(50 * time.Millisecond) })
	go k.Run(stop)
	return k, status, out, starts
}

// Die Hardware-Ausgabe knackt bei jedem Start. Der Halter öffnet sie nie selbst (das knackte zu einer beliebigen
// Zeit), sondern hängt sich an, sobald etwas anderes sie geöffnet hat, gibt einen Puffer Stille vor und hält sie
// dann offen, ohne weiter zu schreiben (keine Rechenzeit).
func TestOutputKeeperHoldsAfterFirstUse(t *testing.T) {
	k, status, out, starts := keepSetup(t, `cat > "$1"`)
	time.Sleep(150 * time.Millisecond)
	if starts.Load() != 0 {
		t.Fatalf("geöffnet, obwohl die Ausgabe zu war: %d", starts.Load())
	}
	os.WriteFile(status, []byte("state: RUNNING\nowner_pid   : 1\n"), 0o644)
	time.Sleep(200 * time.Millisecond)
	os.WriteFile(status, []byte("state: RUNNING\n"), 0o644)
	time.Sleep(200 * time.Millisecond)
	b, _ := os.ReadFile(out)
	if starts.Load() != 1 || len(b) != 4096*8 || !k.holding() {
		t.Fatalf("Starts %d, Stille %d Bytes, hält %v", starts.Load(), len(b), k.holding())
	}
	for _, c := range b {
		if c != 0 {
			t.Fatal("keine Stille")
		}
	}
}

// Endet der Halter (aplay-Fehler), startet er erst nach einer Pause wieder und nur bei geöffneter Ausgabe.
func TestOutputKeeperRestartsWithBackoff(t *testing.T) {
	_, status, _, starts := keepSetup(t, `exit 1`)
	os.WriteFile(status, []byte("state: RUNNING\n"), 0o644)
	time.Sleep(500 * time.Millisecond)
	if n := starts.Load(); n < 2 || n > 4 {
		t.Fatalf("Starts in 0,5 s: %d", n)
	}
}

// Beim Beenden schließt der Halter stdin: aplay spielt den Rest und endet, die Ausgabe wird frei.
func TestOutputKeeperStopReleases(t *testing.T) {
	dir := t.TempDir()
	status, done := filepath.Join(dir, "status"), filepath.Join(dir, "done")
	os.WriteFile(status, []byte("state: RUNNING\n"), 0o644)
	k := newOutputKeeper(&outputKeepSpec{Status: status, PCM: "test_sink", Format: "S32_LE", Prime: 64})
	k.poll = 20 * time.Millisecond
	k.cmd = func(pcm, format string) *exec.Cmd {
		return exec.Command("sh", "-c", `cat >/dev/null; touch "$1"`, "keep", done)
	}
	stop := make(chan struct{})
	go k.Run(stop)
	time.Sleep(150 * time.Millisecond)
	close(stop)
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(done); err != nil || k.holding() {
		t.Fatalf("nicht freigegeben: %v, hält %v", err, k.holding())
	}
}

// Invoke: der Halter sitzt auf dem gemeinsamen dmix der Hersteller-Software (Format der Hardware).
func TestOutputKeepInvoke(t *testing.T) {
	s := targets["invoke"].OutputKeep
	if s == nil || s.Status != "/proc/asound/card1/pcm0p/sub0/status" || s.PCM != "afterparty_sink" || s.Format != "S32_LE" || s.Prime != 4096*8 {
		t.Fatalf("%+v", s)
	}
}
