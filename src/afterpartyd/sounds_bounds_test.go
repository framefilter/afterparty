package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// wavWith: RIFF/WAVE mit fmt (48 kHz Stereo 16 bit) und danach einem Block id mit der angegebenen Länge
func wavWith(id string, n uint32, body int) []byte {
	b := []byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x02\x00\x80\xbb\x00\x00\x00\xee\x02\x00\x04\x00\x10\x00")
	h := make([]byte, 8)
	copy(h, id)
	binary.LittleEndian.PutUint32(h[4:], n)
	return append(append(b, h...), make([]byte, body)...)
}

// SEC-5: Blocklängen nahe 2^32 (auf 32 bit negativ) enden mit einem Fehler, ohne Endlosschleife und ohne Panik.
// tests/run.sh lässt diesen Test zusätzlich mit GOARCH=386 laufen (int mit 32 bit wie auf dem Gerät).
func TestParseWAVHostileLengths(t *testing.T) {
	for _, c := range []struct {
		id string
		n  uint32
	}{{"junk", 0xfffffff8}, {"junk", 0xfffffff9}, {"junk", 0xfffffff0}, {"data", 0xfffffff8}, {"data", 0x7fffffff}, {"LIST", 0x80000000}} {
		done := make(chan any, 1)
		go func() {
			defer func() { done <- recover() }()
			parseWAV(wavWith(c.id, c.n, 16))
		}()
		select {
		case p := <-done:
			if p != nil {
				t.Errorf("%s %#x: Panik %v", c.id, c.n, p)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s %#x: hängt", c.id, c.n)
		}
	}
}

// SEC-6: Ein WAV über der Grenze wird abgelehnt, bevor die Abtastwerte (8 Byte je Wert) angelegt werden.
func TestParseWAVTooLong(t *testing.T) {
	secs := maxDecodeSecs + 5
	n := secs * 48000 * 4
	if _, err := parseWAV(wavWith("data", uint32(n), n)); err == nil {
		t.Fatalf("%d s angenommen", secs)
	}
	if d, err := parseWAV(wavWith("data", 48000*4, 48000*4)); err != nil || d.seconds() != 1 {
		t.Fatalf("1 s: %v", err)
	}
}

// SEC-6: Die Dekodierung über GStreamer endet bei zu viel Ausgabe und nach einer Höchstzeit, statt den Speicher zu
// füllen oder ewig zu warten.
func TestDecodeOtherBounded(t *testing.T) {
	dir := t.TempDir()
	gst := filepath.Join(dir, "gst-launch-1.0")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	os.WriteFile(gst, []byte("#!/bin/sh\nexec cat /dev/zero\n"), 0o755)
	start := time.Now()
	if _, err := decodeOther([]byte("ID3 kein echtes mp3")); err == nil {
		t.Fatal("endlose Ausgabe angenommen")
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("zu langsam: %v", time.Since(start))
	}
	old := decodeTimeout
	decodeTimeout = 500 * time.Millisecond
	t.Cleanup(func() { decodeTimeout = old })

	os.WriteFile(gst, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755)
	start = time.Now()
	if _, err := decodeOther([]byte("ID3")); err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("Höchstzeit: %v nach %v", err, time.Since(start))
	}
}
