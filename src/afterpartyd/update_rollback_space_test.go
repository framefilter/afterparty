package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// rollbackDir: /data mit einer 6 MB großen, an Ort und Stelle ersetzten Datei (ca-certificates.crt: apply-update.sh
// kopiert sie nach .prev statt sie zu verlinken) und einer apply-update.sh, die ihre Umgebung festhält.
func rollbackDir(t *testing.T) (cfg string, priv ed25519.PrivateKey) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg = updateDir(t, pub)
	os.WriteFile(filepath.Join(dataDir, "ca-certificates.crt"), []byte(strings.Repeat("c", 6<<20)), 0o644)
	os.WriteFile(filepath.Join(dataDir, "apply-update.sh"),
		[]byte("echo \"noprev=${AFTERPARTY_NO_PREV:-}\" > \"$(dirname \"$0\")/applied\"\n"), 0o755)
	return cfg, priv
}

func waitApplied(t *testing.T) string {
	t.Helper()
	for i := 0; i < 50; i++ {
		if b, err := os.ReadFile(filepath.Join(dataDir, "applied")); err == nil {
			return strings.TrimSpace(string(b))
		}
		time.Sleep(20 * time.Millisecond)
	}
	return ""
}

// Ohne Platz für die Rücknahme-Kopie (.prev) installiert der Lautsprecher nicht: die Beobachtung danach könnte sonst
// nicht zurücknehmen. Abgelehnt wird vor der Übergabe an apply-update.sh, mit einer klaren Meldung (in Home Assistant
// als Update-Status), die Stufe verworfen. Weboberfläche, Home Assistant und die nächtliche Installation gehen alle
// über installPackage.
func TestUpdateRefusedWithoutRollbackSpace(t *testing.T) {
	cfg, priv := rollbackDir(t)
	pkg := signedPkg(t, priv, map[string]string{"VERSION": "v1.1.0\n", "ca-certificates.crt": "neu"})
	freeSpace(t, 12) // Stufe winzig; die Kopie bräuchte 6 MB plus 8 MB Reserve
	err := updateFromFile(cfg, pkg)
	if err == nil || !strings.Contains(english(err), "rollback copy") || !strings.Contains(english(err), "-without-rollback") {
		t.Fatalf("Fehler %v", englishErr{err})
	}
	if !strings.Contains(err.Error(), "Rücknahme") {
		t.Fatalf("deutsch: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, ".stage-web")); err == nil {
		t.Fatal("Stufe nicht verworfen")
	}
	if waitApplied(t) != "" {
		t.Fatal("trotzdem übergeben")
	}
}

// Von Hand (afterpartyd -update-file … -without-rollback) geht es ohne Kopie; apply-update.sh erfährt es.
func TestUpdateWithoutRollbackOverride(t *testing.T) {
	cfg, priv := rollbackDir(t)
	pkg := signedPkg(t, priv, map[string]string{"VERSION": "v1.1.0\n", "ca-certificates.crt": "neu"})
	freeSpace(t, 12)
	if err := updateFromFileMode(cfg, pkg, true); err != nil {
		t.Fatal(englishErr{err})
	}
	if got := waitApplied(t); got != "noprev=1" {
		t.Fatalf("apply-update.sh: %q", got)
	}
}

// Verlinkte Dateien kosten nichts; ohne Hardlinks (anderes Dateisystem) wird jede ersetzte Datei kopiert.
func TestRollbackCopyWithoutHardlinks(t *testing.T) {
	cfg, priv := rollbackDir(t)
	os.MkdirAll(filepath.Join(dataDir, "bin"), 0o755)
	os.WriteFile(filepath.Join(dataDir, "bin", "gross"), []byte(strings.Repeat("g", 6<<20)), 0o755)
	pkg := signedPkg(t, priv, map[string]string{"VERSION": "v1.1.0\n", "bin/gross": "neu"})
	freeSpace(t, 12)
	if err := updateFromFile(cfg, pkg); err != nil {
		t.Fatalf("verlinkt: %v", englishErr{err})
	}
	if waitApplied(t) != "noprev=" {
		t.Fatal("nicht übergeben")
	}
	os.Remove(filepath.Join(dataDir, "applied"))
	old := hardlinksWork
	hardlinksWork = func(string) bool { return false }
	t.Cleanup(func() { hardlinksWork = old })
	if err := updateFromFile(cfg, pkg); err == nil || !strings.Contains(english(err), "rollback copy") {
		t.Fatalf("ohne Hardlinks: %v", englishErr{err})
	}
}

// prevSpace: /data hat base MB frei, ohne die alte Rücknahme-Kopie zusätzlich extra MB.
func prevSpace(t *testing.T, base, extra int64) {
	old := dataFree
	dataFree = func() (int64, bool) {
		if _, err := os.Stat(filepath.Join(dataDir, ".prev")); err == nil {
			return base << 20, true
		}
		return (base + extra) << 20, true
	}
	t.Cleanup(func() { dataFree = old })
}

// Die Rücknahme-Kopie des installierten Stands bleibt nach der Bestätigung (Hook); braucht das nächste Update ihren
// Platz, entfernt es sie beim Auspacken, aber nur, wenn das reicht: verlinkte Dateien machen keinen Platz frei.
func TestUpdateMakesRoomFromOldRollbackCopy(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := updateDir(t, pub)
	os.WriteFile(filepath.Join(dataDir, "apply-update.sh"), []byte("exit 0\n"), 0o755)
	os.MkdirAll(filepath.Join(dataDir, ".prev", "bin"), 0o755)
	os.WriteFile(filepath.Join(dataDir, ".prev", "bin", "alt"), []byte(strings.Repeat("a", 6<<20)), 0o755)
	pkg := signedPkg(t, priv, map[string]string{"VERSION": "v1.1.0\n", "bin/afterpartyd": strings.Repeat("n", 6<<20)})
	prevSpace(t, 12, 6) // 6 MB plus 8 MB Reserve: erst ohne die alte Kopie
	if err := updateFromFile(cfg, pkg); err != nil {
		t.Fatal(englishErr{err})
	}
	if _, err := os.Stat(filepath.Join(dataDir, ".prev")); err == nil {
		t.Fatal("alte Rücknahme-Kopie nicht entfernt")
	}
}

func TestUpdateKeepsRollbackCopyThatFreesNothing(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := updateDir(t, pub)
	os.MkdirAll(filepath.Join(dataDir, ".prev", "bin"), 0o755)
	os.MkdirAll(filepath.Join(dataDir, "bin"), 0o755)
	big := filepath.Join(dataDir, "bin", "gross")
	os.WriteFile(big, []byte(strings.Repeat("g", 6<<20)), 0o755)
	os.Link(big, filepath.Join(dataDir, ".prev", "bin", "gross")) // noch installiert: frei würde nichts
	pkg := signedPkg(t, priv, map[string]string{"VERSION": "v1.1.0\n", "bin/afterpartyd": strings.Repeat("n", 6<<20)})
	freeSpace(t, 12)
	if err := updateFromFile(cfg, pkg); err == nil || !strings.Contains(english(err), "not enough space on /data") {
		t.Fatalf("%v", englishErr{err})
	}
	if _, err := os.Stat(filepath.Join(dataDir, ".prev", "bin", "gross")); err != nil {
		t.Fatal("Rücknahme-Kopie entfernt, obwohl das keinen Platz schafft")
	}
}
