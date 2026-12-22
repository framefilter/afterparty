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
	"syscall"
	"testing"

	"relsign/release"
)

// signedPkg: Paket mit den Dateien files, signiert für v1.1.0 und dieses Gerät; Pfad und Signatur daneben.
func signedPkg(t *testing.T, priv ed25519.PrivateKey, files map[string]string) string {
	t.Helper()
	body := mkTarGz(t, files)
	sum := sha256.Sum256(body)
	sig, err := release.Sign(priv, release.Manifest{Version: "v1.1.0", Target: hw.Package, SHA256: hex.EncodeToString(sum[:])})
	if err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(t.TempDir(), "afterparty-v1.1.0.tar.gz")
	os.WriteFile(pkg, body, 0o644)
	os.WriteFile(pkg+".sig", sig, 0o644)
	return pkg
}

// updateDir: leeres /data/afterparty mit v1.0.4 und einer Konfiguration, die pub als Update-Schlüssel nennt.
func updateDir(t *testing.T, pub ed25519.PublicKey) string {
	t.Helper()
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
	os.WriteFile(filepath.Join(dataDir, "VERSION"), []byte("v1.0.4\n"), 0o644)
	cfg := filepath.Join(dataDir, "config")
	os.WriteFile(cfg, []byte("TARGET=\""+hw.ID+"\"\nUPDATE_PUBKEY=\""+base64.StdEncoding.EncodeToString(pub)+"\"\n"), 0o600)
	return cfg
}

// Symbolische Links und andere als normale Dateien werden abgelehnt, für das Paket wie für die Signatur.
func TestUpdateRefusesLinksAndSpecialFiles(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := updateDir(t, pub)
	pkg := signedPkg(t, priv, map[string]string{"VERSION": "v1.1.0\n", "bin/afterpartyd": "x", "apply-update.sh": "exit 0\n"})
	dir := t.TempDir()
	link := filepath.Join(dir, "link.tar.gz")
	os.Symlink(pkg, link)
	os.Symlink(pkg+".sig", link+".sig")
	if err := updateFromFile(cfg, link); err == nil || !strings.Contains(english(err), "symbolic links") {
		t.Fatalf("Paket als Link: %v", englishErr{err})
	}
	sigLink := filepath.Join(dir, "p.tar.gz")
	b, _ := os.ReadFile(pkg)
	os.WriteFile(sigLink, b, 0o644)
	os.Symlink(pkg+".sig", sigLink+".sig")
	if err := updateFromFile(cfg, sigLink); err == nil || !strings.Contains(english(err), "symbolic links") {
		t.Fatalf("Signatur als Link: %v", englishErr{err})
	}
	fifo := filepath.Join(dir, "fifo.tar.gz")
	syscall.Mkfifo(fifo, 0o600)
	if err := updateFromFile(cfg, fifo); err == nil || !strings.Contains(english(err), "not a regular file") {
		t.Fatalf("FIFO: %v", englishErr{err})
	}
	if err := updateFromFile(cfg, dir); err == nil || !strings.Contains(english(err), "not a regular file") {
		t.Fatalf("Verzeichnis: %v", englishErr{err})
	}
	if _, err := os.Stat(filepath.Join(dataDir, ".stage-web")); err == nil {
		t.Fatal("trotzdem ausgepackt")
	}
}

// Ausgepackt wird nur, was sich vom installierten Stand unterscheidet (wie install.sh): Platz braucht nur das.
// Auf dem Invoke passte ein vollständiges Paket (ausgepackt fast 60 MB) sonst nicht auf /data.
func TestUpdateStagesOnlyChangedFiles(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := updateDir(t, pub)
	big := strings.Repeat("g", 6<<20)
	os.MkdirAll(filepath.Join(dataDir, "bin"), 0o755)
	os.WriteFile(filepath.Join(dataDir, "bin", "gross"), []byte(big), 0o755)
	os.WriteFile(filepath.Join(dataDir, "bin", "afterpartyd"), []byte("alt"), 0o755)
	os.WriteFile(filepath.Join(dataDir, "apply-update.sh"), []byte("exit 0\n"), 0o755)
	pkg := signedPkg(t, priv, map[string]string{"VERSION": "v1.1.0\n", "bin/gross": big, "bin/afterpartyd": "neu",
		"bin/neu": "n", "apply-update.sh": "exit 0\n"})
	freeSpace(t, 12) // 6 MB unverändert: mit allem wären es über 6 MB plus 8 MB Reserve
	if err := updateFromFile(cfg, pkg); err != nil {
		t.Fatal(englishErr{err})
	}
	var got []string
	filepath.WalkDir(filepath.Join(dataDir, ".stage-web"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			r, _ := filepath.Rel(filepath.Join(dataDir, ".stage-web"), p)
			got = append(got, r)
		}
		return nil
	})
	if strings.Join(got, " ") != "VERSION bin/afterpartyd bin/neu" {
		t.Fatalf("ausgepackt: %v", got)
	}
}

// Signatur, Zielgerät und Version werden vor dem Kopieren geprüft: ein fremdes Paket belegt keinen Platz auf /data.
// Die Meldung ist zweisprachig (Protokoll englisch).
func TestUpdateChecksSignatureBeforeCopy(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	cfg := updateDir(t, pub)
	pkg := signedPkg(t, other, map[string]string{"VERSION": "v1.1.0\n", "bin/afterpartyd": "x"})
	freeSpace(t, 1)
	err := updateFromFile(cfg, pkg)
	if err == nil || !strings.Contains(english(err), "not signed with this speaker's update key") {
		t.Fatalf("%v", englishErr{err})
	}
	if !strings.Contains(err.Error(), "Update-Schlüssel") {
		t.Fatalf("deutsch: %v", err)
	}
}

// Das Paket wird genau einmal gelesen: Prüfsumme und Auspacken sehen dieselben Bytes. Was auch immer während des
// Lesens mit der Datei geschieht (an Ort und Stelle überschrieben oder durch eine andere ersetzt): installiert wird nur
// das Geprüfte, oder das Update wird abgelehnt und die Stufe verworfen. Nie der ausgetauschte Inhalt.
func TestUpdateSwapWhileReading(t *testing.T) {
	good, bad := make([]byte, 3<<20), make([]byte, 3<<20)
	rand.Read(good)
	rand.Read(bad)
	for _, inPlace := range []bool{true, false} {
		pub, priv, _ := ed25519.GenerateKey(rand.Reader)
		cfg := updateDir(t, pub)
		files := map[string]string{"VERSION": "v1.1.0\n", "bin/afterpartyd": string(good), "bin/zweite": string(good[:1<<20]), "apply-update.sh": "exit 0\n"}
		pkg := signedPkg(t, priv, files)
		files["bin/afterpartyd"], files["bin/zweite"] = string(bad), string(bad[:1<<20])
		evil := mkTarGz(t, files)
		swapped := false
		old := updateEntryRead
		updateEntryRead = func() {
			if swapped {
				return
			}
			swapped = true
			if inPlace {
				f, _ := os.OpenFile(pkg, os.O_WRONLY, 0)
				f.Write(evil)
				f.Close()
			} else {
				os.WriteFile(pkg+".neu", evil, 0o644)
				os.Rename(pkg+".neu", pkg)
			}
		}
		err := updateFromFile(cfg, pkg)
		updateEntryRead = old
		stage := filepath.Join(dataDir, ".stage-web")
		for name, want := range map[string][]byte{"bin/afterpartyd": good, "bin/zweite": good[:1<<20]} {
			b, rerr := os.ReadFile(filepath.Join(stage, name))
			if err == nil && !bytes.Equal(b, want) {
				t.Fatalf("an Ort und Stelle %v: %s nicht das Geprüfte (%v)", inPlace, name, rerr)
			}
		}
		if _, serr := os.Stat(stage); err != nil && serr == nil {
			t.Fatalf("an Ort und Stelle %v: abgelehnt (%v), Stufe bleibt liegen", inPlace, englishErr{err})
		}
		if !inPlace && err != nil {
			t.Fatalf("ersetzt: %v", englishErr{err})
		}
		if inPlace && err == nil {
			t.Fatal("an Ort und Stelle überschrieben, trotzdem angenommen (Prüfsumme hätte nicht passen dürfen)")
		}
	}
}

// Ein verändertes Paket mit der Signatur des Originals: abgelehnt, die Stufe ist weg.
func TestUpdateModifiedPackageRefused(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := updateDir(t, pub)
	files := map[string]string{"VERSION": "v1.1.0\n", "bin/afterpartyd": "echt", "apply-update.sh": "exit 0\n"}
	pkg := signedPkg(t, priv, files)
	files["bin/afterpartyd"] = "fals"
	os.WriteFile(pkg, mkTarGz(t, files), 0o644)
	if err := updateFromFile(cfg, pkg); err == nil || !strings.Contains(english(err), "package modified") {
		t.Fatalf("%v", englishErr{err})
	}
	if _, err := os.Stat(filepath.Join(dataDir, ".stage-web")); err == nil {
		t.Fatal("Stufe bleibt liegen")
	}
}

// copyIfDifferent schreibt nur, wenn der Inhalt vom installierten abweicht, ohne Zwischenkopie.
func TestCopyIfDifferent(t *testing.T) {
	dir := t.TempDir()
	inst := filepath.Join(dir, "inst")
	content := strings.Repeat("abcdefgh", 40000) // größer als ein Puffer
	os.WriteFile(inst, []byte(content), 0o644)
	dst := filepath.Join(dir, "neu")
	cases := map[string]string{
		"gleich": content,
		"Mitte":  content[:200000] + "X" + content[200001:],
		"Ende":   content[:len(content)-1] + "X",
		"kürzer": content[:1000],
		"länger": content + "Z",
	}
	for name, c := range cases {
		os.Remove(dst)
		changed, err := copyIfDifferent(dst, strings.NewReader(c), int64(len(c)), inst)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		b, rerr := os.ReadFile(dst)
		if name == "gleich" {
			if changed || rerr == nil {
				t.Fatalf("gleich: geschrieben")
			}
			continue
		}
		if !changed || string(b) != c {
			t.Fatalf("%s: %v, %d Byte statt %d", name, changed, len(b), len(c))
		}
	}
	if changed, err := copyIfDifferent(dst+"2", strings.NewReader("x"), 1, filepath.Join(dir, "fehlt")); err != nil || !changed {
		t.Fatalf("ohne installierte Datei: %v %v", changed, err)
	}
}
