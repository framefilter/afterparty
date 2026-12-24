package main

import (
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Zeit nach dem Start von afterpartyd, ab der ein langer Druck zählt.
func holdAt(h *eraseHold, d time.Duration) time.Time { return h.start.Add(holdStartGuard + d) }

// Langer Druck: Countdown; genau an seinem Ende (nicht davor) beginnt das Löschen, einmal.
func TestHoldFiresAtTheThreshold(t *testing.T) {
	h := newEraseHold("reset-long", time.Now())
	t0 := holdAt(h, 0)
	if r := h.press(t0, "reset-long"); r != holdArmed {
		t.Fatalf("langer Druck: %v", r)
	}
	if f, on := h.left(t0.Add(holdCountdown / 2)); !on || f < 0.45 || f > 0.55 {
		t.Fatalf("Ring zur Hälfte: %.2f %v", f, on)
	}
	if h.due(t0.Add(holdCountdown - time.Millisecond)) {
		t.Fatal("vor dem Ende ausgelöst")
	}
	if !h.due(t0.Add(holdCountdown)) {
		t.Fatal("am Ende nicht ausgelöst")
	}
	if h.due(t0.Add(2 * holdCountdown)) {
		t.Fatal("zweimal ausgelöst")
	}
	if r := h.press(t0.Add(holdCountdown), "micmute"); r != holdIgnored {
		t.Fatalf("Taste nach dem Auslösen: %v", r)
	}
}

// Loslassen vor dem Ende: der Mikrocontroller meldet dann einen kurzen Druck, und jede Taste bricht ab.
func TestHoldCancelsOnEarlyRelease(t *testing.T) {
	for _, other := range []string{"reset", "micmute", "action", "bluetooth", "volumeup"} {
		h := newEraseHold("reset-long", time.Now())
		t0 := holdAt(h, 0)
		h.press(t0, "reset-long")
		if r := h.press(t0.Add(2*time.Second), other); r != holdCancel {
			t.Fatalf("%s: %v statt Abbruch", other, r)
		}
		if h.due(t0.Add(holdCountdown)) || h.due(t0.Add(time.Hour)) {
			t.Fatalf("%s: nach dem Abbruch ausgelöst", other)
		}
		if _, on := h.left(t0.Add(3 * time.Second)); on {
			t.Fatalf("%s: Ring zeigt nach dem Abbruch weiter", other)
		}
		if r := h.press(t0.Add(4*time.Second), other); r != holdPass {
			t.Fatalf("%s: ohne Countdown keine normale Taste: %v", other, r)
		}
	}
}

// Prellen und Wiederholungen: weitere lange Drücke verlängern und verkürzen den Countdown nicht; Prellen (kurze
// Drücke) kann nur abbrechen, nie auslösen.
func TestHoldIgnoresBouncing(t *testing.T) {
	h := newEraseHold("reset-long", time.Now())
	t0 := holdAt(h, 0)
	h.press(t0, "reset-long")
	for i := 1; i <= 4; i++ {
		if r := h.press(t0.Add(time.Duration(i)*time.Second), "reset-long"); r != holdIgnored {
			t.Fatalf("Wiederholung %d: %v", i, r)
		}
	}
	if h.due(t0.Add(holdCountdown - time.Millisecond)) {
		t.Fatal("Wiederholungen haben vorzeitig ausgelöst")
	}
	if !h.due(t0.Add(holdCountdown)) {
		t.Fatal("Wiederholungen haben den Countdown verschoben")
	}

	rng := rand.New(rand.NewSource(1))
	for run := 0; run < 200; run++ {
		h := newEraseHold("reset-long", time.Now())
		now := holdAt(h, 0)
		fired := false
		for i := 0; i < 30; i++ {
			now = now.Add(time.Duration(rng.Intn(300)) * time.Millisecond)
			h.press(now, "reset") // prellender Kontakt: nur kurze Drücke
			fired = fired || h.due(now)
		}
		if fired || h.due(now.Add(time.Hour)) {
			t.Fatal("kurze Drücke haben ausgelöst")
		}
	}
}

// Klemmende Taste: schon beim Start gedrückt (langer Druck in den ersten 2 Minuten) -> ignoriert, auch später, bis
// sie einmal kurz gedrückt wurde. Kein Löschen in einer Schleife.
func TestHoldIgnoresAStuckButtonAfterStart(t *testing.T) {
	h := newEraseHold("reset-long", time.Now())
	if r := h.press(h.start.Add(10*time.Second), "reset-long"); r != holdStuck {
		t.Fatalf("beim Start: %v", r)
	}
	if r := h.press(holdAt(h, time.Minute), "reset-long"); r != holdIgnored {
		t.Fatalf("klemmend, später: %v", r)
	}
	if h.due(holdAt(h, time.Hour)) {
		t.Fatal("klemmende Taste hat ausgelöst")
	}
	h.press(holdAt(h, time.Hour), "reset") // losgelassen und kurz gedrückt
	if r := h.press(holdAt(h, time.Hour+time.Second), "reset-long"); r != holdArmed {
		t.Fatalf("nach einem kurzen Druck: %v", r)
	}
}

// In der App: der lange Druck und der abbrechende Druck lösen keine Tastenaktion aus und gehen nicht an Home
// Assistant; ein kurzer Druck ohne Countdown wirkt wie bisher.
func TestHoldButtonsInTheApp(t *testing.T) {
	ta := newTestApp(t, "2026-01-01 12:00:00")
	oldDir, oldSpawn := dataDir, eraseSpawn
	dataDir, eraseSpawn = t.TempDir(), func() error { return nil } // falls der Countdown abläuft: nichts zu löschen
	t.Cleanup(func() { dataDir, eraseSpawn = oldDir, oldSpawn })
	ta.hold = newEraseHold("reset-long", time.Now().Add(-time.Hour))
	t.Cleanup(ta.hold.abort) // der echte Timer (5 s) löst sonst in einem späteren Test aus
	ta.st.S.Buttons = map[string]map[string]string{"micmute": {"short": "mute_toggle"}}
	ta.onButton("reset-long", "0")
	if _, on := ta.hold.left(time.Now()); !on {
		t.Fatal("kein Countdown")
	}
	ta.onButton("micmute", "0")
	if _, muted, _ := ta.vol.Get(); muted || len(ta.Buttons()) != 0 {
		t.Fatalf("Abbruch wirkte als Taste: stumm %v, Ereignisse %v", muted, ta.Buttons())
	}
	ta.onButton("micmute", "0")
	if _, muted, _ := ta.vol.Get(); !muted || len(ta.Buttons()) != 1 {
		t.Fatalf("Taste ohne Countdown: stumm %v", muted)
	}
	var fr ringFrame
	if ta.eraseScene(time.Now(), &fr) {
		t.Fatal("Ring ohne Countdown")
	}
	ta.onButton("reset-long", "0")
	if !ta.eraseScene(time.Now(), &fr) || fr[0][0] == 0 || fr[0][1] != 0 {
		t.Fatalf("Ring im Countdown: %v", fr)
	}
}

// In der App: nach dem Countdown beginnt das Löschen, einmal; ein abgebrochener Countdown löst später nicht aus.
func TestHoldCountdownStartsTheErase(t *testing.T) {
	ta := newTestApp(t, "2026-01-01 12:00:00")
	oldDir, oldSpawn := dataDir, eraseSpawn
	spawned := 0
	dataDir, eraseSpawn = t.TempDir(), func() error { spawned++; return nil }
	t.Cleanup(func() { dataDir, eraseSpawn = oldDir, oldSpawn })
	os.MkdirAll(filepath.Join(dataDir, "lib"), 0o755) // installiert, sonst lehnt startErase ab
	os.WriteFile(filepath.Join(dataDir, manifestRel), []byte("0 755 ./bin/afterpartyd\n0 755 ./hook.sh\n"), 0o644)
	ta.hold = newEraseHold("reset-long", time.Now().Add(-time.Hour))
	t.Cleanup(ta.hold.abort) // der echte Timer (5 s) löst sonst in einem späteren Test aus
	ta.onButton("reset-long", "0")
	ta.onButton("volumeup", "0") // abgebrochen
	ta.holdDue(ta.hold)          // der Zeitgeber des abgebrochenen Countdowns
	if spawned != 0 {
		t.Fatal("abgebrochener Countdown hat ausgelöst")
	}
	ta.onButton("reset-long", "0")
	ta.hold.armed = ta.hold.armed.Add(-holdCountdown) // Countdown vorbei
	ta.holdDue(ta.hold)
	ta.holdDue(ta.hold)
	if spawned != 1 {
		t.Fatalf("Löschen %d-mal gestartet", spawned)
	}
	var fr ringFrame
	if !ta.eraseScene(time.Now(), &fr) || fr[0][0] == 0 {
		t.Fatal("Ring nach dem Auslösen nicht rot")
	}
}
