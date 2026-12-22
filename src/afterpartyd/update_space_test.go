package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"relsign/release"
)

// freeSpace: /data hat genau mb MB frei (für diesen Test).
func freeSpace(t *testing.T, mb int64) {
	old := dataFree
	dataFree = func() (int64, bool) { return mb << 20, true }
	t.Cleanup(func() { dataFree = old })
}

// Zu wenig Platz: das Update bricht ab, bevor es etwas auspackt, mit einer klaren Meldung.
func TestUpdateRefusedWithoutSpace(t *testing.T) {
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
	os.WriteFile(filepath.Join(dataDir, "VERSION"), []byte("v1.0.4\n"), 0o644)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	body := mkTarGz(t, map[string]string{"VERSION": "v1.1.0\n", "bin/afterpartyd": strings.Repeat("x", 6<<20)})
	sum := sha256.Sum256(body)
	sig, _ := release.Sign(priv, release.Manifest{Version: "v1.1.0", Target: hw.Package, SHA256: hex.EncodeToString(sum[:])})
	freeSpace(t, 12) // Paket gepackt winzig, ausgepackt 6 MB: mit Reserve zu viel
	err := (&app{}).installPackage(bytes.NewReader(body), sig, base64.StdEncoding.EncodeToString(pub))
	if err == nil || !strings.Contains(english(err), "not enough space on /data") || !strings.Contains(english(err), "needs 6 MB") {
		t.Fatalf("Fehler %v", englishErr{err})
	}
	if _, err := os.Stat(filepath.Join(dataDir, ".stage-web")); err == nil {
		t.Fatal("trotzdem ausgepackt")
	}
}
