package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"relsign/release"
)

// Adressen der Kanal-Manifeste: GitHub-Releases (Assets, nicht die API) oder ein Spiegel-Verzeichnis.
func TestManifestURLs(t *testing.T) {
	api := "https://api.github.com/repos/o/r/releases/latest"
	for _, c := range []struct{ base, ch, want string }{
		{api, "stable", "https://github.com/o/r/releases/latest/download/manifest.json"},
		{api, "beta", "https://github.com/o/r/releases/download/beta/manifest.json"},
		{"https://mirror.example/lf/", "beta", "https://mirror.example/lf/beta/manifest.json"},
		{"file:///data/afterparty/updates/", "stable", "file:///data/afterparty/updates/stable/manifest.json"},
		{"https://example.com/api/latest", "stable", ""}, // alte Release-API: kein Manifest
	} {
		if got, _ := manifestURL(c.base, c.ch); got != c.want {
			t.Errorf("%s %s: %q, erwartet %q", c.base, c.ch, got, c.want)
		}
	}
}

type channelServer struct {
	srv    *httptest.Server
	priv   ed25519.PrivateKey
	files  map[string][]byte
	hits   map[string]int
	pubB64 string
}

// newChannelServer: HTTPS-Spiegel mit /m/<kanal>/manifest.json(.sig); der Client des Updates vertraut ihm.
func newChannelServer(t *testing.T) *channelServer {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	cs := &channelServer{priv: priv, files: map[string][]byte{}, hits: map[string]int{}, pubB64: base64.StdEncoding.EncodeToString(pub)}
	cs.srv = httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		cs.hits[r.URL.Path]++
		if r.URL.Path == "/redirect" {
			http.Redirect(rw, r, "http://example.invalid/x", http.StatusFound)
			return
		}
		b, ok := cs.files[r.URL.Path]
		if !ok {
			http.NotFound(rw, r)
			return
		}
		rw.Write(b)
	}))
	t.Cleanup(cs.srv.Close)
	old := updateHTTP
	updateHTTP = cs.srv.Client()
	updateHTTP.CheckRedirect = httpsOnlyRedirect
	t.Cleanup(func() { updateHTTP = old })
	return cs
}

// publish legt ein signiertes Manifest für ch ab (key: anderer Schlüssel, wenn nicht nil).
func (cs *channelServer) publish(t *testing.T, ch, servedAs, version string, key ed25519.PrivateKey) {
	t.Helper()
	if key == nil {
		key = cs.priv
	}
	body, err := release.EncodeChannel(release.Channel{Channel: ch, Version: version, Title: "Afterparty " + version,
		Notes: "## Neu", ReleaseURL: "https://github.com/o/r/releases/tag/" + version,
		Packages: map[string]release.ChannelPackage{hw.Package: {URL: cs.srv.URL + "/p.tar.gz", Sig: cs.srv.URL + "/p.tar.gz.sig",
			SHA256: strings.Repeat("a", 64), Size: 10}}})
	if err != nil {
		t.Fatal(err)
	}
	cs.files["/m/"+servedAs+"/manifest.json"] = body
	cs.files["/m/"+servedAs+"/manifest.json.sig"] = release.SignChannel(key, body)
}

func channelApp(t *testing.T, cs *channelServer, ch string) *testApp {
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
	os.WriteFile(filepath.Join(dataDir, "VERSION"), []byte("v1.0.4\n"), 0o644)
	ta := newTestApp(t, "2026-01-05 08:00:00")
	ta.cfg.Set(map[string]string{"UPDATE_PUBKEY": cs.pubB64, "UPDATE_CHECK": "on"})
	ta.st.Update(func(s *Settings) { s.Update.URL, s.Update.Channel = cs.srv.URL+"/m/", ch })
	return ta
}

// Without a choice the running version decides; a choice always counts.
func TestChannelDefault(t *testing.T) {
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
	ta := newTestApp(t, "2026-01-05 08:00:00")
	for _, c := range []struct{ version, chosen, want string }{
		{"v1.0.4-150-gabcdef0", "", "beta"}, {"v1.1.0", "", "stable"}, {"dev", "", "stable"},
		{"v1.0.4-150-gabcdef0", "stable", "stable"}, {"v1.1.0", "beta", "beta"},
	} {
		os.WriteFile(filepath.Join(dataDir, "VERSION"), []byte(c.version+"\n"), 0o644)
		ta.st.Update(func(s *Settings) { s.Update.Channel = c.chosen })
		if got := ta.channel(); got != c.want || ta.updateStatus().Channel != c.want {
			t.Errorf("%+v: %q, status %q", c, got, ta.updateStatus().Channel)
		}
	}
}

// Kanal-Manifest: signiert mit UPDATE_PUBKEY, für den verlangten Kanal; bietet Version, Text und Paket an.
func TestChannelCheck(t *testing.T) {
	cs := newChannelServer(t)
	ta := channelApp(t, cs, "beta")
	cs.publish(t, "beta", "beta", "v1.0.5-3-gabc1234", nil)
	info, err := ta.checkUpdate()
	if err != nil || !info.Available || info.Latest != "v1.0.5-3-gabc1234" || info.Notes != "## Neu" ||
		info.asset != cs.srv.URL+"/p.tar.gz" || info.ReleaseURL == "" || info.Channel != "beta" {
		t.Fatalf("%+v %v", info, err)
	}
	// ein stable-Manifest unter der beta-Adresse gilt nicht
	cs.publish(t, "stable", "beta", "v1.0.6", nil)
	if _, err := ta.checkUpdate(); err == nil {
		t.Error("Manifest eines anderen Kanals angenommen")
	}
	// anderer Schlüssel: neuere Version erschienen, aber nicht für diesen Lautsprecher
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	cs.publish(t, "beta", "beta", "v1.0.6", other)
	if info, err := ta.checkUpdate(); err != nil || info.Available || !info.KeyMismatch {
		t.Errorf("fremder Schlüssel: %+v %v", info, err)
	}
	// keine neuere Version
	cs.publish(t, "beta", "beta", "v1.0.4", nil)
	if info, err := ta.checkUpdate(); err != nil || info.Available {
		t.Errorf("gleiche Version angeboten: %+v %v", info, err)
	}
}

// Ohne gestellte Uhr wird nichts geladen (TLS und Signaturen hängen an der Zeit).
func TestChannelNeedsTheClock(t *testing.T) {
	cs := newChannelServer(t)
	ta := channelApp(t, cs, "stable")
	cs.publish(t, "stable", "stable", "v1.0.5", nil)
	ta.clock = func() time.Time { return time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC) }
	if _, err := ta.checkUpdate(); err == nil || cs.hits["/m/stable/manifest.json"] != 0 {
		t.Fatalf("mit Uhr im Jahr 2000 geladen: %v", err)
	}
}

// Weiterleitung von https auf http: abgelehnt.
func TestChannelRefusesHTTPRedirect(t *testing.T) {
	cs := newChannelServer(t)
	if _, err := fetchLimited(cs.srv.URL+"/redirect", 1024); err == nil {
		t.Fatal("Weiterleitung auf http angenommen")
	}
	if _, err := fetchLimited("file:///etc/passwd", 1024); err == nil {
		t.Fatal("Datei außerhalb des Spiegel-Verzeichnisses gelesen")
	}
}
