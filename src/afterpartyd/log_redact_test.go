package main

import (
	"bytes"
	"log"
	"strings"
	"testing"
)

// Ein Sendspin-Pairing-Token (SP:, Version, base32) ist ein dauerhaftes Geheimnis: in keiner Protokollzeile von
// afterpartyd, gleich woher der Text kommt (Fehlertext, Antwort von sendspin-cli).
func TestLogRedactsPairingTokens(t *testing.T) {
	tok := "SP:0" + strings.Repeat("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", 3) + "AB"
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(redactingWriter{&buf})
	defer log.SetOutput(old)
	logf("Sendspin: unexpected answer %q", "token "+tok+" end")
	log.Printf("pair-token: %s", "SP:1"+strings.Repeat("Q", 38))
	log.Printf("old: %s", "SP:09ZX8100ABCDEFGHIJ8899KLMNOPQRSTUVWXYZ01") // ältere Fassungen: anderes Alphabet, auch 0, 1, 8, 9
	out := buf.String()
	if strings.Contains(out, tok[:20]) || strings.Contains(out, "SP:1QQQQ") || strings.Contains(out, "SP:09ZX") {
		t.Fatalf("Token im Protokoll: %q", out)
	}
	if strings.Count(out, "SP:<redacted>") != 3 || !strings.Contains(out, " end") {
		t.Fatalf("Zeile nicht erhalten: %q", out)
	}
}
