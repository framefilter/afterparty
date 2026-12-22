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
