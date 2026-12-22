package release

import (
	"crypto/ed25519"
	"encoding/base64"
	"slices"
	"strings"
	"testing"
)

// Die Kopfzeilen sind Teil des signierten Formats: installierte Lautsprecher prüfen genau diese Bytes. Der Wechsel
// zur neuen Kopfzeile geht in zwei Schritten (FORK_NOTES.md, "Signature header"): Release 6 prüft beide und signiert
// alt, ab Release 7 wird neu signiert.
const oldName = "leucht" + "feuer"

var (
	oldPkg = oldName + "-release-v2"
	newPkg = "afterparty-release-v2"
	oldCh  = oldName + "-channel-v1"
	newCh  = "afterparty-channel-v1"
)

func seedKey() ed25519.PrivateKey { return ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize)) }

func TestReleaseSignatureBytesBothHeaders(t *testing.T) {
	priv := seedKey()
	m := Manifest{Version: "v1.1.0", Target: "invoke", SHA256: sum}
	for _, h := range []string{oldPkg, newPkg} {
		msg := h + "\nversion: v1.1.0\ntarget: invoke\nsha256: " + sum + "\n"
		want := msg + "signature: " + base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(msg))) + "\n"
		got, err := sign(priv, m, h)
		if err != nil || string(got) != want {
			t.Fatalf("%s: Bytes weichen ab:\n%s", h, got)
		}
		if v, err := Verify([]byte(want), priv.Public().(ed25519.PublicKey)); err != nil || v != m {
			t.Fatalf("%s: nicht angenommen: %v", h, err)
		}
	}
}

// Diese Version signiert mit der neuen Kopfzeile: Release 6 (prüft beide) nimmt es an, Release 5 (nur die alte) nicht.
func TestSignNewHeaderBridgeOnly(t *testing.T) {
	priv := seedKey()
	pub := priv.Public().(ed25519.PublicKey)
	sig, err := Sign(priv, Manifest{Version: "v1.1.0", Target: "invoke", SHA256: sum})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(sig), newPkg+"\n") {
		t.Fatalf("nicht mit der neuen Kopfzeile signiert:\n%s", sig)
	}
	if _, err := verify(sig, pub, []string{newPkg, oldPkg}); err != nil {
		t.Fatalf("Release 6 lehnte ab: %v", err)
	}
	if _, err := verify(sig, pub, []string{oldPkg}); err == nil {
		t.Fatal("Regel von Release 5 nahm es an")
	}
}

// Release 5 prüft nur die alte Kopfzeile: ein Paket mit der neuen lehnt es ab (deshalb geht es nur über die Brücke).
func TestRelease5RejectsNewHeader(t *testing.T) {
	priv := seedKey()
	sig, _ := sign(priv, Manifest{Version: "v1.1.0", Target: "invoke", SHA256: sum}, newPkg)
	if _, err := verify(sig, priv.Public().(ed25519.PublicKey), []string{oldPkg}); err == nil {
		t.Fatal("Regel von Release 5 nahm die neue Kopfzeile an")
	}
	if !slices.Contains(acceptHeaders, newPkg) || !slices.Contains(acceptHeaders, oldPkg) {
		t.Fatalf("geprüft werden: %v", acceptHeaders)
	}
}

func TestChannelHeaders(t *testing.T) {
	priv := seedKey()
	pub := priv.Public().(ed25519.PublicKey)
	body, err := EncodeChannel(Channel{Channel: "stable", Version: "v1.1.0", Packages: map[string]ChannelPackage{
		"invoke": {URL: "https://example.org/p.tar.gz", Sig: "https://example.org/p.tar.gz.sig", SHA256: sum, Size: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(SignChannel(priv, body)); !strings.HasPrefix(got, newCh+"\nsignature: ") {
		t.Fatalf("Kanal nicht mit der neuen Kopfzeile signiert: %q", got)
	}
	if _, err := verifyChannel(body, SignChannel(priv, body), pub, "stable", []string{newCh, oldCh}); err != nil {
		t.Fatalf("Release 6 lehnte den Kanal ab: %v", err)
	}
	for _, h := range []string{oldCh, newCh} {
		sig := signChannel(priv, body, h)
		if _, err := VerifyChannel(body, sig, pub, "stable"); err != nil {
			t.Fatalf("%s: nicht angenommen: %v", h, err)
		}
	}
	if _, err := verifyChannel(body, signChannel(priv, body, newCh), pub, "stable", []string{oldCh}); err == nil {
		t.Fatal("Regel von Release 5 nahm die neue Kanal-Kopfzeile an")
	}
}
