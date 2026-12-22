package release

import (
	"crypto/ed25519"
	"encoding/json"
	"strings"
	"testing"
)

func channelFixture() Channel {
	return Channel{
		Channel: "stable", Version: "v1.1.0", Title: "Afterparty v1.1.0", Notes: "## Neu\n- \"Zitat\" und <b>",
		ReleaseURL: "https://github.com/o/r/releases/tag/v1.1.0",
		Packages: map[string]ChannelPackage{"invoke": {
			URL:    "https://github.com/o/r/releases/download/v1.1.0/afterparty-v1.1.0-invoke.tar.gz",
			Sig:    "https://github.com/o/r/releases/download/v1.1.0/afterparty-v1.1.0-invoke.tar.gz.sig",
			SHA256: sum, Size: 1234}},
	}
}

// Ein Kanal-Manifest ist über seine genauen Bytes signiert; jede Änderung, ein fremder Schlüssel oder ein anderer
// Kanal als der verlangte macht es ungültig.
func TestChannelSignVerify(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	body, err := EncodeChannel(channelFixture())
	if err != nil {
		t.Fatal(err)
	}
	sig := SignChannel(priv, body)
	c, err := VerifyChannel(body, sig, pub, "stable")
	if err != nil || c.Version != "v1.1.0" || c.Packages["invoke"].Size != 1234 || c.Notes != channelFixture().Notes {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := VerifyChannel([]byte(strings.Replace(string(body), "v1.1.0", "v1.2.0", 1)), sig, pub, "stable"); err == nil {
		t.Error("veränderte Bytes angenommen")
	}
	other, _, _ := ed25519.GenerateKey(nil)
	if _, err := VerifyChannel(body, sig, other, "stable"); err == nil {
		t.Error("fremder Schlüssel angenommen")
	}
	if _, err := VerifyChannel(body, sig, pub, "beta"); err == nil {
		t.Error("stable-Manifest als beta angenommen")
	}
	if _, err := VerifyChannel(body, []byte("AAAA\n"), pub, "stable"); err == nil {
		t.Error("Signatur ohne Kopfzeile angenommen")
	}
}

// Ungültige Angaben werden schon beim Erzeugen abgelehnt und beim Prüfen nicht angenommen.
func TestChannelFieldChecks(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	for name, f := range map[string]func(*Channel){
		"Kanal":      func(c *Channel) { c.Channel = "nightly" },
		"Version":    func(c *Channel) { c.Version = "latest" },
		"http":       func(c *Channel) { p := c.Packages["invoke"]; p.URL = "http://x/p.tar.gz"; c.Packages["invoke"] = p },
		"Prüfsumme":  func(c *Channel) { p := c.Packages["invoke"]; p.SHA256 = "ab"; c.Packages["invoke"] = p },
		"Größe":      func(c *Channel) { p := c.Packages["invoke"]; p.Size = 0; c.Packages["invoke"] = p },
		"Signatur":   func(c *Channel) { p := c.Packages["invoke"]; p.Sig = ""; c.Packages["invoke"] = p },
		"ohne Paket": func(c *Channel) { c.Packages = nil },
	} {
		c := channelFixture()
		f(&c)
		if _, err := EncodeChannel(c); err == nil {
			t.Errorf("%s: erzeugt", name)
		}
		body, _ := json.Marshal(c) // ohne die Prüfungen von EncodeChannel
		if _, err := VerifyChannel(body, SignChannel(priv, body), pub, c.Channel); err == nil {
			t.Errorf("%s: angenommen", name)
		}
	}
	// file:// für einen Spiegel auf dem Gerät selbst
	c := channelFixture()
	p := c.Packages["invoke"]
	p.URL, p.Sig = "file:///data/afterparty/updates/p.tar.gz", "file:///data/afterparty/updates/p.tar.gz.sig"
	c.Packages["invoke"] = p
	if _, err := EncodeChannel(c); err != nil {
		t.Errorf("file://: %v", err)
	}
}

// Versionen mit Beta-Kennung vergleichbar? Nein: der Beta-Kanal trägt Versionen wie git describe (v1.1.0-3-gabc).
func TestChannelVersionsComparable(t *testing.T) {
	c := channelFixture()
	c.Channel, c.Version = "beta", "v1.1.0-3-gabc1234"
	if _, err := EncodeChannel(c); err != nil {
		t.Fatal(err)
	}
}
