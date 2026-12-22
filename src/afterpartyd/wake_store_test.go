package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestMain: das Testprogramm ist auch der Kindprozess der Modellprüfung (wie afterpartyd -wake-check).
func TestMain(m *testing.M) {
	if os.Getenv("LF_WAKE_CHECK_CHILD") == "1" {
		n := len(os.Args)
		os.Exit(wakeCheckChild(os.Args[n-2], os.Args[n-1]))
	}
	wakeCheckCmd = func(ctx context.Context, dir, name string) *exec.Cmd {
		c := exec.CommandContext(ctx, os.Args[0], "-test.run=^$", "--", dir, name)
		c.Env = append(os.Environ(), "LF_WAKE_CHECK_CHILD=1")
		return c
	}
	// /run des Rechners ist nicht beschreibbar (Sperre der Updates): ein eigenes für die Tests
	d, err := os.MkdirTemp("", "lf-run-")
	if err != nil {
		panic(err)
	}
	runDir = d
	code := m.Run()
	os.RemoveAll(d)
	os.Exit(code)
}

// wakeStoreSetup: eingebaute Modelle (Hey Jarvis, Okay Nabu) und ein leerer Speicher für eigene.
func wakeStoreSetup(t *testing.T) *testApp {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.version = "v1.0.4-200"
	wakeDir = testWakeDir(t)
	b, _ := os.ReadFile(filepath.Join(wakeDir, "hey_jarvis.tflite"))
	os.WriteFile(filepath.Join(wakeDir, "okay_nabu.tflite"), b, 0o644)
	os.WriteFile(filepath.Join(wakeDir, "okay_nabu.json"), []byte(`{"type":"micro","wake_word":"Okay Nabu","version":2,
"micro":{"probability_cutoff":0.97,"sliding_window_size":5}}`), 0o644)
	wakeCustomDir = filepath.Join(t.TempDir(), "wake-custom")
	os.MkdirAll(wakeCustomDir, 0o700)
	wakeGen.Add(1)
	return ta
}

func testModel(t *testing.T) []byte {
	b, err := os.ReadFile("../wakeword/testdata/hey_jarvis.tflite")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func manifestOf(phrase string, cutoff float64, window int) []byte {
	b, _ := json.Marshal(map[string]any{"type": "micro", "wake_word": phrase, "version": 2, "trained_languages": []string{"en"},
		"micro": map[string]any{"probability_cutoff": cutoff, "sliding_window_size": window, "feature_step_size": 10}})
	return b
}

func storeFiles(t *testing.T) []string {
	var out []string
	filepath.Walk(wakeCustomDir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && p != wakeCustomDir {
			rel, _ := filepath.Rel(wakeCustomDir, p)
			out = append(out, rel)
		}
		return nil
	})
	return out
}

// Ein eigenes Modell wird im eigenen Prozess geprüft und erst danach verwendbar (mit Prüfvermerk: Prüfsumme, Version,
// Zeit je Schritt). Abgelehnte hinterlassen nichts.
func TestWakeInstallChecked(t *testing.T) {
	ta := wakeStoreSetup(t)
	m, err := ta.installWake("user", "hey_computer", manifestOf("Hey Computer", 0.97, 5), testModel(t))
	if err != nil {
		t.Fatal(err)
	}
	got := wakeModels(nil, ta.version)
	i := slices.IndexFunc(got, byName("user_hey_computer"))
	if m.Name != "user_hey_computer" || i < 0 || got[i].Phrase != "Hey Computer" || got[i].MsPerStep <= 0 || len(got[i].SHA256) != 64 {
		t.Fatalf("installiert: %+v, Katalog %+v", m, got)
	}
	big := make([]byte, 9<<10)
	for name, c := range map[string]struct{ manifest, model []byte }{
		"Schwelle 0":      {manifestOf("X", 0, 5), testModel(t)},
		"Fenster 30":      {manifestOf("X", 0.9, 30), testModel(t)},
		"kein Modell":     {manifestOf("X", 0.9, 5), []byte("<html>")},
		"Beschreibung":    {[]byte(`{"type":"openwakeword"}`), testModel(t)},
		"Steuerzeichen":   {manifestOf("Hey\nX", 0.9, 5), testModel(t)},
		"zu groß":         {manifestOf("X", 0.9, 5), make([]byte, 600<<10)},
		"Beschreibung 9K": {append(manifestOf("X", 0.9, 5)[:0:0], append([]byte(`{"pad":"`+string(big)), []byte(`"}`)...)...), testModel(t)},
	} {
		if _, err := ta.installWake("user", "abgelehnt", c.manifest, c.model); err == nil {
			t.Errorf("%s: angenommen", name)
		}
	}
	if f := storeFiles(t); !slices.Equal(f, []string{"user", "user/hey_computer.json", "user/hey_computer.ok", "user/hey_computer.tflite"}) {
		t.Fatalf("Reste im Speicher: %v", f)
	}
}

// Höchstens 8 eigene Modelle und 1 MB zusammen.
func TestWakeStoreLimits(t *testing.T) {
	ta := wakeStoreSetup(t)
	dir := filepath.Join(wakeCustomDir, "user")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "a.tflite"), make([]byte, 500<<10), 0o600)
	os.WriteFile(filepath.Join(dir, "b.tflite"), make([]byte, 500<<10), 0o600)
	if _, err := ta.installWake("user", "c", manifestOf("C", 0.97, 5), testModel(t)); err == nil || !strings.Contains(english(err), "1 MB") {
		t.Fatalf("über 1 MB: %v", err)
	}
	os.Remove(filepath.Join(dir, "a.tflite"))
	os.Remove(filepath.Join(dir, "b.tflite"))
	for i := range 8 {
		os.WriteFile(filepath.Join(dir, string(rune('a'+i))+".tflite"), make([]byte, 10), 0o600)
	}
	if _, err := ta.installWake("user", "neun", manifestOf("Neun", 0.97, 5), testModel(t)); err == nil || !strings.Contains(english(err), "at most 8") {
		t.Fatalf("neuntes Modell: %v", err)
	}
	if _, err := ta.installWake("user", "a", manifestOf("A", 0.97, 5), testModel(t)); err != nil {
		t.Fatalf("Ersetzen eines vorhandenen zählt nicht doppelt: %v", err)
	}
}

// Stürzt die Prüfung ab oder überzieht sie die Frist, ist das Modell abgelehnt; der Dienst läuft weiter.
func TestWakeCheckChildFails(t *testing.T) {
	ta := wakeStoreSetup(t)
	old, oldT := wakeCheckCmd, wakeCheckTimeout
	t.Cleanup(func() { wakeCheckCmd, wakeCheckTimeout = old, oldT })
	wakeCheckTimeout = 300 * time.Millisecond
	for name, cmd := range map[string]string{"Absturz": "exit 2", "Frist": "sleep 5", "Unsinn": "echo kaputt"} {
		wakeCheckCmd = func(ctx context.Context, dir, n string) *exec.Cmd { return exec.CommandContext(ctx, "sh", "-c", cmd) }
		if _, err := ta.installWake("user", "x", manifestOf("X", 0.97, 5), testModel(t)); err == nil {
			t.Errorf("%s: angenommen", name)
		}
	}
	if f := storeFiles(t); len(f) > 1 {
		t.Fatalf("Reste: %v", f)
	}
}

// Absturzschutz: steht beim Start noch der Merker vom Laden, bleibt das Modell beiseite, bis es neu geprüft ist.
// Nach einem Update (andere Version) prüft der Start neu. Eine geänderte Datei lädt nicht.
func TestWakeCrashGuardAndRecheck(t *testing.T) {
	ta := wakeStoreSetup(t)
	m, err := ta.installWake("user", "mein_wort", manifestOf("Mein Wort", 0.97, 5), testModel(t))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(m.path(".loading"), nil, 0o600)
	sweepWakeCrashes()
	cat := wakeCatalog(nil, ta.version)
	if i := slices.IndexFunc(cat, byName("user_mein_wort")); i < 0 || cat[i].usable() || !strings.Contains(cat[i].Error, "stopped while loading") {
		t.Fatalf("nach Absturz beim Laden: %+v", cat)
	}
	ta.recheckWakeAfterUpdate()
	if slices.ContainsFunc(wakeModels(nil, ta.version), byName("user_mein_wort")) {
		t.Fatal("beiseitegelegtes Modell beim Start von selbst wieder in Gebrauch")
	}
	if err := ta.recheckWake("user_mein_wort"); err != nil || !slices.ContainsFunc(wakeModels(nil, ta.version), byName("user_mein_wort")) {
		t.Fatalf("erneut geprüft: %v", err)
	}
	ta.version = "v1.0.4-201"
	wakeGen.Add(1)
	if slices.ContainsFunc(wakeModels(nil, ta.version), byName("user_mein_wort")) {
		t.Fatal("nach einem Update ungeprüft in Gebrauch")
	}
	ta.recheckWakeAfterUpdate()
	if !slices.ContainsFunc(wakeModels(nil, ta.version), byName("user_mein_wort")) {
		t.Fatal("nach einem Update nicht neu geprüft")
	}
	b, _ := os.ReadFile(m.path(".tflite"))
	b[len(b)-1] ^= 1
	os.WriteFile(m.path(".tflite"), b, 0o600)
	wm := wakeModels(nil, ta.version)
	if _, err := readWakeModel(wm[slices.IndexFunc(wm, byName("user_mein_wort"))]); err == nil {
		t.Fatal("geänderte Modelldatei geladen")
	}
}

// Ausblenden (nur eingebaute), eindeutige Wortformen (eigenes vor eingebautem) und der Ersatz für einen Platz,
// dessen Wort fehlt: der andere Platz, sonst das erste nicht ausgeblendete, nie ein ausgeblendetes.
func TestWakeHiddenUniqueFallback(t *testing.T) {
	ta := wakeStoreSetup(t)
	if _, err := ta.installWake("user", "jarvis2", manifestOf("hey jarvis", 0.97, 5), testModel(t)); err != nil {
		t.Fatal(err)
	}
	set := VoiceSettings{WakeWords: []string{"hey_jarvis"}}
	offered := wakeOffered(wakeModels(nil, ta.version))
	if slices.ContainsFunc(offered, byName("hey_jarvis")) || !slices.ContainsFunc(offered, byName("user_jarvis2")) {
		t.Fatalf("gleiche Wortform: %+v", offered)
	}
	if got := ta.activeWakeWords(set); !slices.Equal(got, []string{"user_jarvis2"}) {
		t.Fatalf("verdecktes Wort: %v", got)
	}
	if ta.setWakeHidden("user_jarvis2", true) == nil {
		t.Fatal("eigenes Modell ausgeblendet statt gelöscht")
	}
	ta.deleteWake("user_jarvis2")
	if err := ta.setWakeHidden("hey_jarvis", true); err != nil {
		t.Fatal(err)
	}
	set = ta.st.Voice()
	set.WakeWords = []string{"hey_jarvis", "okay_nabu"}
	if got := ta.activeWakeWords(set); !slices.Equal(got, []string{"okay_nabu"}) {
		t.Fatalf("ausgeblendet: %v", got)
	}
	if en, _ := ta.wakeProblem(set); !strings.Contains(en, "hey_jarvis") || !strings.Contains(en, "hidden") {
		t.Fatalf("Grund: %q", en)
	}
	set.WakeWords = []string{"user_weg"}
	if got := ta.activeWakeWords(set); !slices.Equal(got, []string{"okay_nabu"}) {
		t.Fatalf("Ersatz für ein fehlendes Wort: %v", got)
	}
	ta.setWakeHidden("okay_nabu", true)
	if got := ta.activeWakeWords(ta.st.Voice()); len(got) != 0 {
		t.Fatalf("ausgeblendetes Wort als Ersatz: %v", got)
	}
}

// Die Sicherung enthält eigene Modelle, nie Prüfvermerke; nach dem Wiederherstellen prüft der Start sie neu.
func TestWakeBackup(t *testing.T) {
	ta := wakeStoreSetup(t)
	old := dataDir
	dataDir = filepath.Dir(wakeCustomDir)
	t.Cleanup(func() { dataDir = old })
	os.WriteFile(filepath.Join(dataDir, "config"), []byte("DEVICE_NAME=Test\n"), 0o600)
	if _, err := ta.installWake("user", "mein_wort", manifestOf("Mein Wort", 0.97, 5), testModel(t)); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := writeBackup(&buf); err != nil {
		t.Fatal(err)
	}
	names := tarNames(t, buf.Bytes())
	if !slices.Contains(names, "wake-custom/user/mein_wort.tflite") || slices.Contains(names, "wake-custom/user/mein_wort.ok") {
		t.Fatalf("Sicherung: %v", names)
	}
	os.RemoveAll(wakeCustomDir)
	forged := addTar(t, buf.Bytes(), "wake-custom/user/mein_wort.ok", []byte(`{"ok":true}`))
	if _, err := restoreBackup(bytes.NewReader(forged)); err != nil {
		t.Fatal(err)
	}
	wakeGen.Add(1)
	if exists(filepath.Join(wakeCustomDir, "user", "mein_wort.ok")) || slices.ContainsFunc(wakeModels(nil, ta.version), byName("user_mein_wort")) {
		t.Fatal("Prüfvermerk aus der Sicherung übernommen")
	}
	ta.recheckWakeAfterUpdate()
	if !slices.ContainsFunc(wakeModels(nil, ta.version), byName("user_mein_wort")) {
		t.Fatal("nach dem Wiederherstellen nicht neu geprüft")
	}
}

func tarNames(t *testing.T, b []byte) []string {
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	var out []string
	for h, err := tr.Next(); err == nil; h, err = tr.Next() {
		out = append(out, h.Name)
	}
	return out
}

func addTar(t *testing.T, b []byte, name string, data []byte) []byte {
	gz, _ := gzip.NewReader(bytes.NewReader(b))
	tr := tar.NewReader(gz)
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	tw := tar.NewWriter(zw)
	for h, err := tr.Next(); err == nil; h, err = tr.Next() {
		d := new(bytes.Buffer)
		d.ReadFrom(tr)
		tw.WriteHeader(h)
		tw.Write(d.Bytes())
	}
	tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg})
	tw.Write(data)
	tw.Close()
	zw.Close()
	return out.Bytes()
}

// Ein eigenes Modell mit lockerer Schwelle oder kurzem Fenster bekommt beim Hochladen und in der Liste eine Warnung
// mit den empfohlenen Werten (Messung in FORK_NOTES.md, "Wake word settings (measured)"); eines ab der Untergrenze nicht.
func TestWakeLooseSettingWarns(t *testing.T) {
	ta := wakeStoreSetup(t)
	for _, c := range []struct {
		id     string
		cutoff float64
		window int
		warn   bool
	}{{"loose", 0.6, 3, true}, {"short", 0.97, 3, true}, {"low", 0.9, 5, true}, {"floor", 0.95, 5, false}, {"sane", 0.97, 5, false}} {
		m, err := ta.installWake("user", c.id, manifestOf("Wort "+c.id, c.cutoff, c.window), testModel(t))
		if err != nil {
			t.Fatalf("%s: %v", c.id, err)
		}
		got := wakeCatalog(nil, ta.version)
		i := slices.IndexFunc(got, byName("user_"+c.id))
		if i < 0 || (m.Warning != "") != c.warn || (m.WarningDe != "") != c.warn || got[i].Warning != m.Warning || got[i].WarningDe != m.WarningDe {
			t.Fatalf("%s: beim Hochladen %q / %q, in der Liste %+v", c.id, m.Warning, m.WarningDe, got)
		}
		if c.warn && (!strings.Contains(m.Warning, "cutoff 0.97, window 5") || !strings.Contains(m.WarningDe, "Schwelle 0,97, Fenster 5")) {
			t.Errorf("%s: keine Empfehlung: %q / %q", c.id, m.Warning, m.WarningDe)
		}
	}
	for _, b := range wakeCatalog(nil, ta.version) {
		if b.Source == "builtin" && b.Warning != "" {
			t.Errorf("eingebautes Modell mit Warnung: %+v", b)
		}
	}
}
