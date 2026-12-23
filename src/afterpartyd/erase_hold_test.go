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

// Langer Druck: Countdown; danach (nicht davor) bestätigt ein kurzer Druck der Reset-Taste, einmal, und nur in den
// 30 Sekunden danach.
func TestHoldFiresAtTheThreshold(t *testing.T) {
	h := newEraseHold("reset-long", time.Now())
	t0 := holdAt(h, 0)
	if r := h.press(t0, "reset-long"); r != holdArmed {
		t.Fatalf("langer Druck: %v", r)
	}
	if f, on := h.left(t0.Add(holdCountdown / 2)); !on || f < 0.45 || f > 0.55 {
		t.Fatalf("Ring zur Hälfte: %.2f %v", f, on)
	}
	if r := h.press(t0.Add(holdCountdown-time.Millisecond), "reset"); r != holdIgnored || h.fire(t0.Add(holdCountdown-time.Millisecond), t0.Add(holdCountdown-time.Millisecond)) {
		t.Fatalf("kurzer Druck im Countdown (Loslassen): %v", r)
	}
	if !h.waiting(t0.Add(holdCountdown)) {
		t.Fatal("wartet nicht auf die Bestätigung")
	}
	if r := h.press(t0.Add(holdCountdown+time.Second), "reset"); r != holdConfirmed {
		t.Fatalf("Bestätigung: %v", r)
	}
	if !h.fire(t0.Add(holdCountdown+time.Second), t0.Add(holdCountdown+time.Second)) || h.fire(t0.Add(holdCountdown+2*time.Second), t0.Add(holdCountdown+2*time.Second)) {
		t.Fatal("nicht genau einmal ausgelöst")
	}
	if r := h.press(t0.Add(holdCountdown), "micmute"); r != holdIgnored {
		t.Fatalf("Taste nach dem Auslösen: %v", r)
	}
}

// Ohne Bestätigung in den 30 Sekunden: nichts, der Ring geht aus, ein späterer kurzer Druck ist eine normale Taste.
func TestHoldExpiresWithoutConfirmation(t *testing.T) {
	h := newEraseHold("reset-long", time.Now())
	t0 := holdAt(h, 0)
	h.press(t0, "reset-long")
	late := t0.Add(holdCountdown + holdConfirm + time.Second)
	if _, on := h.left(late); on || h.fire(late, late) {
		t.Fatal("nach der Wartezeit noch aktiv")
	}
	if r := h.press(late, "reset"); r != holdPass {
		t.Fatalf("später kurzer Druck: %v", r)
	}
}

// Jede andere Taste bricht ab, im Countdown und in der Wartezeit danach.
func TestHoldCancelsOnOtherButtons(t *testing.T) {
	for _, at := range []time.Duration{2 * time.Second, holdCountdown + 10*time.Second} {
		for _, other := range []string{"micmute", "action", "bluetooth", "volumeup"} {
			h := newEraseHold("reset-long", time.Now())
			t0 := holdAt(h, 0)
			h.press(t0, "reset-long")
			if r := h.press(t0.Add(at), other); r != holdCancel {
				t.Fatalf("%s nach %v: %v statt Abbruch", other, at, r)
			}
			if h.press(t0.Add(at+time.Second), "reset") != holdPass || h.fire(t0.Add(at+time.Second), t0.Add(at+time.Second)) {
				t.Fatalf("%s: nach dem Abbruch bestätigt", other)
			}
			if _, on := h.left(t0.Add(at + time.Second)); on {
				t.Fatalf("%s: Ring zeigt nach dem Abbruch weiter", other)
			}
		}
	}
}

// Prellen und Wiederholungen: weitere lange Drücke verlängern und verkürzen nichts; prellende kurze Drücke allein
// lösen nie aus (ohne langen Druck gibt es nichts zu bestätigen).
func TestHoldIgnoresBouncing(t *testing.T) {
	h := newEraseHold("reset-long", time.Now())
	t0 := holdAt(h, 0)
	h.press(t0, "reset-long")
	for i := 1; i <= 4; i++ {
		if r := h.press(t0.Add(time.Duration(i)*time.Second), "reset-long"); r != holdIgnored {
			t.Fatalf("Wiederholung %d: %v", i, r)
		}
	}
	if h.waiting(t0.Add(holdCountdown-time.Millisecond)) || !h.waiting(t0.Add(holdCountdown)) {
		t.Fatal("Wiederholungen haben den Countdown verschoben")
	}
	rng := rand.New(rand.NewSource(1))
	for run := 0; run < 200; run++ {
		h := newEraseHold("reset-long", time.Now())
		now := holdAt(h, 0)
		for i := 0; i < 30; i++ {
			now = now.Add(time.Duration(rng.Intn(300)) * time.Millisecond)
			if h.press(now, "reset") != holdPass || h.fire(now, now) {
				t.Fatal("kurze Drücke haben ausgelöst")
			}
		}
	}
}

// Klemmende Taste: schon beim Start gedrückt (langer Druck in den ersten 2 Minuten) -> ignoriert, auch später, bis
// sie einmal kurz gedrückt wurde.
func TestHoldIgnoresAStuckButtonAfterStart(t *testing.T) {
	h := newEraseHold("reset-long", time.Now())
	if r := h.press(h.start.Add(10*time.Second), "reset-long"); r != holdStuck {
		t.Fatalf("beim Start: %v", r)
	}
	if r := h.press(holdAt(h, time.Minute), "reset-long"); r != holdIgnored {
		t.Fatalf("klemmend, später: %v", r)
	}
	h.press(holdAt(h, time.Hour), "reset") // losgelassen und kurz gedrückt
	if r := h.press(holdAt(h, time.Hour+time.Second), "reset-long"); r != holdArmed {
		t.Fatalf("nach einem kurzen Druck: %v", r)
	}
}

// stubPress: ein echter Druck der Reset-Taste (Datei der Sperre im Verzeichnis nur für root; hier dem Testbenutzer).
// at: Zeit des Drucks; Null = keiner.
func stubPress(t *testing.T, at time.Time) {
	t.Helper()
	oldRun, oldUID := runDir, proofUID
	t.Cleanup(func() { runDir, proofUID = oldRun, oldUID })
	if filepath.Base(runDir) != "proofrun" {
		runDir = filepath.Join(t.TempDir(), "proofrun")
	}
	proofUID = uint32(os.Getuid())
	os.MkdirAll(filepath.Join(runDir, "afterparty"), 0o700)
	p := filepath.Join(runDir, "afterparty", resetPressedName)
	if at.IsZero() {
		os.Remove(p)
		return
	}
	os.WriteFile(p, nil, 0o600)
	os.Chtimes(p, at, at)
}

// In der App: der lange Druck, der abbrechende Druck und die Bestätigung lösen keine Tastenaktion aus und gehen nicht
// an Home Assistant; ein kurzer Druck ohne Countdown wirkt wie bisher. Ausgelöst nur mit dem Beweis des Geräts.
func TestHoldButtonsInTheApp(t *testing.T) {
	ta := newTestApp(t, "2026-01-01 12:00:00")
	oldDir, oldSpawn := dataDir, eraseSpawn
	spawned := new(int)
	dataDir, eraseSpawn = t.TempDir(), func() error { *spawned++; return nil }
	t.Cleanup(func() { dataDir, eraseSpawn = oldDir, oldSpawn })
	os.MkdirAll(filepath.Join(dataDir, "lib"), 0o755)
	os.WriteFile(filepath.Join(dataDir, manifestRel), []byte("0 755 ./bin/afterpartyd\n0 755 ./hook.sh\n"), 0o644)
	ta.hold = newEraseHold("reset-long", time.Now().Add(-time.Hour))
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
	if _, on := ta.hold.left(time.Now()); on {
		t.Fatal("neuer Countdown gleich nach dem Abbruch")
	}
	ta.hold.quiet = time.Time{} // 2 Minuten später
	ta.onButton("reset-long", "0")
	if !ta.eraseScene(time.Now(), &fr) || fr[0][0] == 0 || fr[0][1] != 0 {
		t.Fatalf("Ring im Countdown: %v", fr)
	}
	ta.hold.armed = ta.hold.armed.Add(-holdCountdown) // Countdown vorbei
	confirmInApp(t, ta, spawned)
}

// Der Beweis gilt nur aus einem Verzeichnis, das nur root (hier: dem Besitzer) gehört und das andere nicht lesen.
func TestPressProofNeedsARootOnlyFolder(t *testing.T) {
	stubPress(t, time.Now())
	if _, err := takeResetPress(time.Now()); err != nil {
		t.Fatal(err)
	}
	stubPress(t, time.Now())
	os.Chmod(filepath.Join(runDir, "afterparty"), 0o755)
	if _, err := takeResetPress(time.Now()); err == nil {
		t.Fatal("Verzeichnis für alle lesbar angenommen")
	}
	stubPress(t, time.Now())
	proofUID++
	if _, err := takeResetPress(time.Now()); err == nil {
		t.Fatal("fremder Besitzer angenommen")
	}
}

// Ein Druck zählt einmal: der Beweis ist danach weg, auch wenn das Ereignis nichts bewirkte (hier: ein kurzer Druck
// im Countdown, der ignoriert wird). Für die Bestätigung zählt nur ein Druck nach dem Ende des Countdowns.
func TestResetPressCountsOnce(t *testing.T) {
	stubPress(t, time.Now())
	if pr := takePress("reset", time.Now()); !pr.ok() {
		t.Fatal(pr.err)
	}
	if pr := takePress("reset", time.Now()); pr.ok() {
		t.Fatal("derselbe Druck zählte zweimal")
	}
	stubPress(t, time.Now())
	if pr := takePress("action", time.Now()); pr.ok() {
		t.Fatal("andere Taste mit Beweis")
	}
	ta := newTestApp(t, "2026-01-01 12:00:00")
	ta.hold = newEraseHold("reset-long", time.Now().Add(-time.Hour))
	ta.onButton("reset-long", "0")
	stubPress(t, time.Now())
	ta.onButton("reset", "short") // im Countdown: ignoriert, aber verbraucht
	if _, err := os.Stat(filepath.Join(runDir, "afterparty", resetPressedName)); err == nil {
		t.Fatal("ignorierter Druck nicht verbraucht")
	}
	h := newEraseHold("reset-long", time.Now())
	t0 := holdAt(h, 0)
	h.press(t0, "reset-long")
	open := t0.Add(holdCountdown)
	if h.fire(open.Add(time.Second), open.Add(-time.Millisecond)) {
		t.Fatal("Druck aus dem Countdown hat bestätigt")
	}
	if !h.fire(open.Add(time.Second), open) {
		t.Fatal("Druck zur Öffnung der Wartezeit nicht angenommen")
	}
}

// Nach Abbruch oder Ablauf 2 Minuten kein neuer Countdown: ein vorgetäuschter langer Druck hält den Ring nicht an.
func TestHoldCooldownAfterCancelOrExpiry(t *testing.T) {
	h := newEraseHold("reset-long", time.Now())
	t0 := holdAt(h, 0)
	h.press(t0, "reset-long")
	h.press(t0.Add(time.Second), "micmute") // Abbruch
	if r := h.press(t0.Add(time.Second+holdCooldown-time.Millisecond), "reset-long"); r != holdIgnored {
		t.Fatalf("in der Sperrzeit nach dem Abbruch: %v", r)
	}
	t1 := t0.Add(time.Second + holdCooldown)
	if r := h.press(t1, "reset-long"); r != holdArmed {
		t.Fatalf("nach der Sperrzeit: %v", r)
	}
	end := t1.Add(holdCountdown + holdConfirm)
	if r := h.press(end.Add(time.Second), "reset-long"); r != holdIgnored {
		t.Fatalf("nach dem Ablauf: %v", r)
	}
	if _, on := h.left(end.Add(time.Second)); on {
		t.Fatal("Ring nach dem Ablauf")
	}
	if r := h.press(end.Add(holdCooldown+time.Millisecond), "reset-long"); r != holdArmed {
		t.Fatalf("nach Ablauf und Sperrzeit: %v", r)
	}
}

// confirmInApp: nach dem Countdown löst nur ein echter, frischer Druck aus, kein vorgetäuschter und kein alter.
func confirmInApp(t *testing.T, ta *testApp, spawned *int) {
	t.Helper()
	// über WAMP vorgetäuscht (kein Beweis der Sperre): nichts
	stubPress(t, time.Time{})
	ta.onButton("reset", "short")
	if *spawned != 0 || !ta.hold.waiting(time.Now()) {
		t.Fatal("ohne Beweis des Geräts ausgelöst oder abgebrochen")
	}
	stubPress(t, time.Now().Add(-time.Minute)) // ein alter Druck zählt nicht
	ta.onButton("reset", "short")
	if *spawned != 0 {
		t.Fatal("mit altem Druck ausgelöst")
	}
	stubPress(t, time.Now())
	ta.onButton("reset", "short")
	if *spawned != 1 || len(ta.Buttons()) != 1 {
		t.Fatalf("Bestätigung vom Gerät: gestartet %d, Ereignisse %v", *spawned, ta.Buttons())
	}
}
