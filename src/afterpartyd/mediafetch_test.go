package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// PlayFetched: Die Adresse erreicht gst-launch nie (weder als Argument noch in der Umgebung); der Inhalt kommt über
// stdin, und gst-launch spielt ihn bis zum Ende.
func TestPlayFetchedKeepsURLOutOfGst(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "AUDIODATEN")
	}))
	defer srv.Close()
	out := filepath.Join(t.TempDir(), "stdin")
	var args []string
	p := newPlayer(map[string]string{"": "afterparty_test"})
	p.gst = func(url, sink string) *exec.Cmd { t.Fatal("gst mit Adresse gestartet"); return nil }
	p.gstIn = func(sink string) *exec.Cmd {
		c := exec.Command("sh", "-c", `cat > "$0"; echo "Got EOS"`, out)
		args = c.Args
		return c
	}
	url := srv.URL + "/stream.flac?x=1!fakesink"
	p.PlayFetched("media", "Test", url)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if k, _, _, _ := p.Info(); k == "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if b, _ := os.ReadFile(out); string(b) != "AUDIODATEN" {
		t.Fatalf("stdin: %q", b)
	}
	if strings.Contains(strings.Join(args, " "), "fakesink") || strings.Contains(strings.Join(args, " "), srv.URL) {
		t.Fatalf("Adresse in den Argumenten: %v", args)
	}
	for _, a := range gstStdin("afterparty_test").Args {
		if strings.Contains(a, "uri") || strings.Contains(a, "http") {
			t.Fatalf("gstStdin: %v", gstStdin("x").Args)
		}
	}
}

// openMedia: nur http/https; Weiterleitungen werden geprüft (keine file://-Adresse über einen Umweg), Fehlerstatus ist
// ein Fehler.
func TestOpenMediaChecksRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/datei":
			http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
		case "/kaputt":
			http.Redirect(w, r, "http://host/mit\"anführung", http.StatusFound)
		case "/fehlt":
			http.NotFound(w, r)
		default:
			io.WriteString(w, "ok")
		}
	}))
	defer srv.Close()
	for _, path := range []string{"/datei", "/kaputt", "/fehlt"} {
		if b, err := openMedia(srv.URL + path); err == nil {
			b.Close()
			t.Errorf("%s angenommen", path)
		}
	}
	for _, u := range []string{"file:///etc/passwd", "ftp://x/y", "http://x/a b"} {
		if _, err := openMedia(u); err == nil {
			t.Errorf("%s angenommen", u)
		}
	}
	b, err := openMedia(srv.URL + "/gut")
	if err != nil {
		t.Fatal(err)
	}
	b.Close()
}
