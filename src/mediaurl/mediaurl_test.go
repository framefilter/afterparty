package mediaurl

import (
	"strings"
	"testing"
)

func TestCheckAccepts(t *testing.T) {
	for _, u := range []string{
		"http://x",
		"https://stream.example.org:8443/live.mp3?sid=1&t=2#frag",
		"http://192.168.1.5:8123/api/tts_proxy/abc.mp3",
		"https://cdn.example/a%20b!c,d;e=f(g)h.mp3",
		"https://user:pw@host/a",
		"https://[fe80::1]:8000/x",
	} {
		if err := Check(u); err != nil {
			t.Errorf("%q abgelehnt: %v", u, err)
		}
	}
}

func TestCheckRejects(t *testing.T) {
	for _, u := range []string{
		"",
		"file:///etc/shadow",
		"fd://0",
		"HTTP://x",
		"httpx://x",
		"http://",
		"http:///pfad",
		"//x/a",
		"http://x/a b",
		"http://x/a\t!\tfilesink\tlocation=/tmp/p",
		"http://x/a\n!",
		"http://x/a\r",
		"http://x/a\" ! filesink location=/tmp/p \"",
		"http://x/a'b",
		"http://x/a\\ b",
		"http://x/a\x00",
		"http://x/a\x7f",
		"http://x/a b",
		"http://x/a b",
		"http://x/\xff",
		"http://x/" + strings.Repeat("a", MaxLen),
	} {
		if err := Check(u); err == nil {
			t.Errorf("%.60q angenommen", u)
		}
	}
}
