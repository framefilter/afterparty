package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"afterparty/esphomeapi"
)

// Home Assistant ordnet git-describe-Versionen nicht (AwesomeVersion liest "-154-ga893433" als Vorabversion): die
// Update-Entität meldet vX.Y.Z.N, die volle Kennung steht im Titel und in der Zusammenfassung.
func TestHAVersion(t *testing.T) {
	f, err := os.Open("testdata/ha_versions.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	n := 0
	for sc := bufio.NewScanner(f); sc.Scan(); {
		l := strings.Fields(sc.Text())
		if len(l) != 2 || strings.HasPrefix(l[0], "#") {
			continue
		}
		n++
		if got := haVersion(l[0]); got != l[1] {
			t.Errorf("haVersion(%q) = %q, erwartet %q", l[0], got, l[1])
		}
	}
	if n < 10 {
		t.Fatalf("nur %d Versionen gelesen", n)
	}
	// Alles andere bleibt, wie es ist (kein Vergleich möglich, Home Assistant zeigt es nur an)
	for _, v := range []string{"dev", "v1.0.4-183-g6a1fad3-dirty", "work-tag-79-ga893433", "6a1fad3", "1.0.4-3-gabc1234"} {
		want := v
		if v == "1.0.4-3-gabc1234" {
			want = "1.0.4.3"
		}
		if got := haVersion(v); got != want {
			t.Errorf("haVersion(%q) = %q, erwartet %q", v, got, want)
		}
	}
}

func TestFirmwareStateVersions(t *testing.T) {
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
	os.WriteFile(filepath.Join(dataDir, "VERSION"), []byte("v1.0.4-183-g6a1fad3\n"), 0o644)
	ta, s := esphomeSetup(t, "")
	u := newUpdater(ta.app)
	ta.app.updates = u
	fw := findEntity(s, "firmware").state().(*esphomeapi.UpdateStateResponse)
	if fw.CurrentVersion != "v1.0.4.183" || fw.LatestVersion != "v1.0.4.183" || !strings.Contains(fw.Title, "v1.0.4-183-g6a1fad3") {
		t.Fatalf("ohne Angebot: %+v", fw)
	}
	u.offer = updateInfo{Available: true, Latest: "v1.0.4-184-gabcdef1", Notes: "## Neu"}
	fw = findEntity(s, "firmware").state().(*esphomeapi.UpdateStateResponse)
	if fw.LatestVersion != "v1.0.4.184" || !strings.HasPrefix(fw.ReleaseSummary, "v1.0.4-184-gabcdef1") ||
		!strings.Contains(fw.ReleaseSummary, "## Neu") {
		t.Fatalf("mit Angebot: %+v", fw)
	}
}

// Lange Release-Texte (Release-API bis 125000 Zeichen) sprengten die Nachricht an Home Assistant (höchstens 64 KiB je
// Nachricht): höchstens 48 KiB, an einer Zeichengrenze, die Version vorn. Übliche Notizen bleiben ganz (Home
// Assistant zeigt sie als Release-Notes).
func TestFirmwareSummaryCapped(t *testing.T) {
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
	os.WriteFile(filepath.Join(dataDir, "VERSION"), []byte("v1.0.4-183-g6a1fad3\n"), 0o644)
	ta, s := esphomeSetup(t, "")
	u := newUpdater(ta.app)
	ta.app.updates = u
	u.offer = updateInfo{Available: true, Latest: "v1.0.5", Notes: strings.Repeat("Änderung ", 20000)}
	fw := findEntity(s, "firmware").state().(*esphomeapi.UpdateStateResponse)
	if n := len(fw.ReleaseSummary); n > 48<<10 || !strings.HasPrefix(fw.ReleaseSummary, "v1.0.5\n\nÄnderung") {
		t.Fatalf("Zusammenfassung: %d Bytes, Anfang %q", n, fw.ReleaseSummary[:20])
	}
	if !utf8.ValidString(fw.ReleaseSummary) {
		t.Fatal("abgeschnitten mitten im Zeichen")
	}
	notes := strings.Repeat("- eine Änderung\n", 200)
	u.offer.Notes = notes
	fw = findEntity(s, "firmware").state().(*esphomeapi.UpdateStateResponse)
	if fw.ReleaseSummary != "v1.0.5\n\n"+strings.TrimSpace(notes) {
		t.Fatalf("übliche Notizen gekürzt: %d Bytes", len(fw.ReleaseSummary))
	}
}
