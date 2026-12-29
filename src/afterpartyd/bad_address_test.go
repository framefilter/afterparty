package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A mistyped release address is refused when it is saved. One that is already stored fails the check with a message; it
// used to end afterpartyd, again after every start.
func TestBadReleaseAddress(t *testing.T) {
	for u, ok := range map[string]bool{
		"":                                    true,
		"https://example.org/releases/latest": true,
		"https://example.org:8443/mirror/":    true,
		"file:///data/afterparty/updates/":    true,
		"https://my host/api":                 false,
		"https://":                            false,
		"https:///releases":                   false,
		"https://example.org/%zz":             false,
		"https://example.org:port/":           false,
	} {
		if err := (&UpdateSettings{URL: u}).check(); (err == nil) != ok {
			t.Errorf("%q: %v", u, err)
		}
	}
	a := newTestApp(t, "2026-12-01 12:00:00").app
	a.st.Update(func(s *Settings) { s.Update.URL = "https://my host/api" })
	if _, err := a.checkReleaseAPI(updateInfo{}); err == nil {
		t.Fatal("stored bad address: no error")
	}
}

// Server names come from the radio directory: a bad one is an error, not a crash.
func TestRadioBadServerName(t *testing.T) {
	rb := newRadioBrowser()
	if err := rb.get("https://bad name/json", nil); err == nil {
		t.Fatal("no error")
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"name":"bad name"},{"name":""},{"name":"evil.example/x?"},{"name":"de9.api.radio-browser.info"}]`))
	}))
	defer srv.Close()
	rb.client = srv.Client()
	rb.client.Transport = toServer{srv, rb.client.Transport}
	if got := strings.Join(rb.hosts(), " "); got != "https://de9.api.radio-browser.info" {
		t.Fatalf("hosts: %s", got)
	}
}

// toServer sends every request to the test server.
type toServer struct {
	srv *httptest.Server
	rt  http.RoundTripper
}

func (s toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Host = strings.TrimPrefix(s.srv.URL, "https://")
	return s.rt.RoundTrip(r)
}
