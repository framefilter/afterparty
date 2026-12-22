package release

import (
	"crypto/ed25519"
	"strings"
	"testing"
)

const sum = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestSignVerify(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	m := Manifest{Version: "v1.1.0", Target: "invoke", SHA256: sum}
	sig, err := Sign(priv, m)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Verify(sig, pub)
	if err != nil || got != m {
		t.Fatalf("%+v %v", got, err)
	}
	// jede Angabe ist unterschrieben: Version, Ziel oder Prüfsumme ändern macht die Signatur ungültig
	for _, f := range []func(string) string{
		func(s string) string { return strings.Replace(s, "v1.1.0", "v1.0.0", 1) },
		func(s string) string { return strings.Replace(s, "target: invoke", "target: generic-arm64", 1) },
		func(s string) string { return strings.Replace(s, sum, strings.Repeat("f", 64), 1) },
	} {
		if _, err := Verify([]byte(f(string(sig))), pub); err == nil {
			t.Errorf("veränderte Angabe angenommen: %s", f(string(sig)))
		}
	}
	other, _, _ := ed25519.GenerateKey(nil)
	if _, err := Verify(sig, other); err == nil {
		t.Error("fremder Schlüssel angenommen")
	}
	// altes Format (nur Base64 über die Prüfsumme) gilt nicht mehr
	if _, err := Verify([]byte("AAAA\n"), pub); err == nil {
		t.Error("altes Format angenommen")
	}
	if _, err := Sign(priv, Manifest{Version: "v1.1.0\nx", Target: "invoke", SHA256: sum}); err == nil {
		t.Error("Zeilenumbruch in der Version angenommen")
	}
}

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"v1.0.4", "v1.0.4", 0},
		{"v1.0.5", "v1.0.4", 1},
		{"1.0.4", "v1.0.10", -1},
		{"v1.1.0", "v1.0.99", 1},
		{"v1.0.4-3-gabc123", "v1.0.4", 1},
		{"v1.0.4-3-gabc123", "v1.0.4-12-g0f0f0f", -1},
		{"v2.0.0", "v1.9.9-50-gaaa", 1},
	} {
		got, err := Compare(c.a, c.b)
		if err != nil || got != c.want {
			t.Errorf("Compare(%q, %q) = %d, %v; erwartet %d", c.a, c.b, got, err, c.want)
		}
	}
	for _, bad := range []string{"dev", "v1.0", "v1.0.4-dirty", "v1.0.4-3-gabc-dirty", "77e4cdb", ""} {
		if _, err := Compare(bad, "v1.0.0"); err == nil {
			t.Errorf("%q angenommen", bad)
		}
	}
}
