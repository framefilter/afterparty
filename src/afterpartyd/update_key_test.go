package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"relsign/release"
)

// releaseServer: Release-Seite mit einem Paket v1.1.0 für dieses Gerät, signiert mit priv.
func releaseServer(t *testing.T, priv ed25519.PrivateKey) *httptest.Server {
	body := mkTarGz(t, map[string]string{"VERSION": "v1.1.0\n", "bin/afterpartyd": "x"})
	sum := sha256.Sum256(body)
	sig, err := release.Sign(priv, release.Manifest{Version: "v1.1.0", Target: hw.Package, SHA256: hex.EncodeToString(sum[:])})
	if err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := "afterparty-v1.1.0-" + hw.Package + ".tar.gz"
		switch r.URL.Path {
		case "/latest":
			json.NewEncoder(w).Encode(map[string]any{"tag_name": "v1.1.0", "assets": []map[string]string{
				{"name": name, "browser_download_url": srv.URL + "/pkg"},
				{"name": name + ".sig", "browser_download_url": srv.URL + "/sig"}}})
		case "/pkg":
			w.Write(body)
		case "/sig":
			w.Write(sig)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// Pakete der Release-Seite, die nicht mit dem Schlüssel dieses Geräts signiert sind (z. B. das Originalprojekt auf
// einem Gerät mit dem Schlüssel eines Forks), bietet die Prüfung nicht an, sondern sagt, warum.
func TestUpdateCheckKeyMismatch(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
	os.WriteFile(filepath.Join(dataDir, "VERSION"), []byte("v1.0.4\n"), 0o644)
	pubA, privA, _ := ed25519.GenerateKey(rand.Reader)
	pubB, _, _ := ed25519.GenerateKey(rand.Reader)
	srv := releaseServer(t, privA)
	ta.st.Update(func(s *Settings) { s.Update.URL = srv.URL + "/latest" })

	ta.cfg.Set(map[string]string{"UPDATE_PUBKEY": base64.StdEncoding.EncodeToString(pubB), "UPDATE_CHECK": "on"})
	info, err := ta.checkUpdate()
	if err != nil || info.Available || !info.KeyMismatch {
		t.Fatalf("fremder Schlüssel: %+v %v", info, err)
	}
	if _, err := ta.updateAvailable(); err == nil || !strings.Contains(english(err), "not signed with this speaker's update key") {
		t.Fatalf("Update trotzdem gestartet: %v", englishErr{err})
	}

	ta.cfg.Set(map[string]string{"UPDATE_PUBKEY": base64.StdEncoding.EncodeToString(pubA)})
	if info, err := ta.checkUpdate(); err != nil || !info.Available || info.KeyMismatch {
		t.Fatalf("eigener Schlüssel: %+v %v", info, err)
	}
}

// GitHub's own address without a signed manifest: no way around it through the unsigned list of releases.
func TestUpdateNoWayAroundTheManifest(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	old, oldT := dataDir, updateHTTP.Transport
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir, updateHTTP.Transport = old, oldT })
	os.WriteFile(filepath.Join(dataDir, "VERSION"), []byte("v1.0.4\n"), 0o644)
	var asked []string
	updateHTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		asked = append(asked, r.URL.String())
		return &http.Response{StatusCode: 404, Status: "404 Not Found", Body: http.NoBody, Header: http.Header{}, Request: r}, nil
	})
	ta.cfg.Set(map[string]string{"UPDATE_CHECK": "on"})
	info, err := ta.checkUpdate()
	if info.Available || !errors.Is(err, errNoRelease) {
		t.Fatalf("%+v %v", info, err)
	}
	for _, u := range asked {
		if strings.Contains(u, "api.github.com") {
			t.Errorf("asked the unsigned list: %s", u)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Update aus einer Datei (über SSH): nur mit dem Schlüssel des Geräts, sonst bleibt alles, wie es ist.
func TestUpdateFromFileChecksKey(t *testing.T) {
	old, oldHW := dataDir, hw
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir, hw = old, oldHW })
	os.WriteFile(filepath.Join(dataDir, "VERSION"), []byte("v1.0.4\n"), 0o644)
	pubB, _, _ := ed25519.GenerateKey(rand.Reader)
	_, privA, _ := ed25519.GenerateKey(rand.Reader)
	cfg := filepath.Join(t.TempDir(), "config")
	os.WriteFile(cfg, []byte("TARGET=\"invoke\"\nUPDATE_PUBKEY=\""+base64.StdEncoding.EncodeToString(pubB)+"\"\n"), 0o600)
	body := mkTarGz(t, map[string]string{"VERSION": "v1.1.0\n", "bin/afterpartyd": "x"})
	sum := sha256.Sum256(body)
	sig, _ := release.Sign(privA, release.Manifest{Version: "v1.1.0", Target: "invoke", SHA256: hex.EncodeToString(sum[:])})
	pkg := filepath.Join(t.TempDir(), "afterparty-v1.1.0-invoke.tar.gz")
	os.WriteFile(pkg, body, 0o644)
	if err := updateFromFile(cfg, pkg); err == nil || !strings.Contains(english(err), ".sig: no such file") {
		t.Fatalf("ohne .sig: %v", englishErr{err})
	}
	os.WriteFile(pkg+".sig", sig, 0o644)
	if err := updateFromFile(cfg, pkg); err == nil {
		t.Fatal("Paket mit fremdem Schlüssel angenommen")
	}
	if _, err := os.Stat(filepath.Join(dataDir, ".stage-web")); err == nil {
		t.Fatal("trotzdem ausgepackt")
	}
}

// UPDATE_CHECK="off": keine Anfrage an die Release-Seite, kein Update von dort; die Seite sagt, warum.
func TestUpdateCheckOff(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
	os.WriteFile(filepath.Join(dataDir, "VERSION"), []byte("v1.0.4\n"), 0o644)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	hits := 0
	srv := releaseServer(t, priv)
	counting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Redirect(w, r, srv.URL+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(counting.Close)
	ta.st.Update(func(s *Settings) { s.Update.URL = counting.URL + "/latest" })
	ta.cfg.Set(map[string]string{"UPDATE_PUBKEY": base64.StdEncoding.EncodeToString(pub), "UPDATE_CHECK": "off"})
	info, err := ta.checkUpdate()
	if err != nil || !info.CheckOff || info.Available || hits != 0 {
		t.Fatalf("%+v %v, %d Anfragen", info, err, hits)
	}
	if err := ta.startUpdate(); err == nil || !strings.Contains(english(err), "release check is off") {
		t.Fatalf("Update gestartet: %v", englishErr{err})
	}
	// empty (the default) searches, like "on"
	for _, v := range []string{"", "on"} {
		hits = 0
		ta.cfg.Set(map[string]string{"UPDATE_CHECK": v})
		if info, err := ta.checkUpdate(); err != nil || info.CheckOff || !info.Available || hits == 0 || info.Channel != "stable" {
			t.Fatalf("%q: %+v %v, %d requests", v, info, err, hits)
		}
	}
}
