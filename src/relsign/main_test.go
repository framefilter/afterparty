package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSignVerify(t *testing.T) {
	d := t.TempDir()
	key, pkg := filepath.Join(d, "k"), filepath.Join(d, "p.tar.gz")
	os.WriteFile(pkg, []byte("paket"), 0o644)
	if err := run([]string{"keygen", key}); err != nil {
		t.Fatal(err)
	}
	k, _ := readKey(key)
	pub := base64Pub(k)
	if run([]string{"sign", key, pkg}) == nil {
		t.Fatal("ohne Version und Ziel signiert")
	}
	if err := run([]string{"sign", key, pkg, "v1.1.0", "invoke"}); err != nil {
		t.Fatal(err)
	}
	sig, _ := os.ReadFile(pkg + ".sig")
	if !strings.Contains(string(sig), "version: v1.1.0\ntarget: invoke\n") {
		t.Fatalf(".sig ohne Version und Ziel:\n%s", sig)
	}
	if err := run([]string{"verify", pub, pkg}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(pkg, []byte("Paket"), 0o644)
	if run([]string{"verify", pub, pkg}) == nil {
		t.Fatal("verändertes Paket gilt als gültig")
	}
}

// Kanal-Manifest aus fertigen Paketen bauen, signieren und prüfen (release.yml, tools/sign-release.sh).
func TestChannelManifest(t *testing.T) {
	d := t.TempDir()
	key := filepath.Join(d, "k")
	run([]string{"keygen", key})
	k, _ := readKey(key)
	pkg := filepath.Join(d, "afterparty-v1.1.0-invoke.tar.gz")
	os.WriteFile(pkg, []byte("paket"), 0o644)
	os.WriteFile(filepath.Join(d, "notes.md"), []byte("## Neu\n"), 0o644)
	out := filepath.Join(d, "manifest.json")
	args := []string{"manifest", "-channel", "stable", "-version", "v1.1.0", "-title", "Afterparty v1.1.0",
		"-notes-file", filepath.Join(d, "notes.md"), "-release-url", "https://github.com/o/r/releases/tag/v1.1.0",
		"-base-url", "https://github.com/o/r/releases/download/v1.1.0", "-o", out, pkg}
	if run(args) == nil {
		t.Fatal("Paket ohne Signatur angenommen")
	}
	if err := run([]string{"sign", key, pkg, "v1.1.0", "invoke"}); err != nil {
		t.Fatal(err)
	}
	if err := run(args); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	for _, want := range []string{`"invoke"`, `releases/download/v1.1.0/afterparty-v1.1.0-invoke.tar.gz.sig"`,
		`"size": 5`, `"notes": "## Neu\n"`} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("%s fehlt:\n%s", want, b)
		}
	}
	if err := run([]string{"sign-manifest", key, out}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"verify-manifest", base64Pub(k), out, "stable"}); err != nil {
		t.Fatal(err)
	}
	if run([]string{"verify-manifest", base64Pub(k), out, "beta"}) == nil {
		t.Fatal("stable-Manifest als beta geprüft")
	}
	// Paketname passt nicht zur Version: abgelehnt
	if run([]string{"manifest", "-channel", "stable", "-version", "v1.2.0", "-base-url", "https://x", "-o", out, pkg}) == nil {
		t.Fatal("Paket einer anderen Version angenommen")
	}
}
