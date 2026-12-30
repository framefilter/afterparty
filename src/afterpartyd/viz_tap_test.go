package main

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// Every player's user may write the light ring's sound file: a shortened one or a link must not harm the daemon.
func TestVizTapFile(t *testing.T) {
	old := vizShmPath
	vizShmPath = filepath.Join(t.TempDir(), "viz")
	t.Cleanup(func() { vizShmPath = old })
	b := make([]byte, vizShmSize)
	binary.LittleEndian.PutUint32(b, vizMagic)
	binary.LittleEndian.PutUint32(b[4:], 44100)
	binary.LittleEndian.PutUint32(b[8:], 2) // written: 2 values, so the last 4 go around the ring
	for i, v := range map[int]float32{0: 3, 1: 4, vizShmN - 2: 1, vizShmN - 1: 2} {
		binary.LittleEndian.PutUint32(b[16+i*4:], math.Float32bits(v))
	}
	os.WriteFile(vizShmPath, b, 0o666)
	tap := reopenTap(nil)
	if tap == nil || reopenTap(tap) != tap {
		t.Fatal("not opened, or opened again without need")
	}
	var got [4]float32
	if rate := tap.last(got[:]); rate != 44100 || got != [4]float32{1, 2, 3, 4} {
		t.Fatalf("%d %v", rate, got)
	}
	// a player that was taken over writes what it likes: no panic, no level that never comes down
	binary.LittleEndian.PutUint32(b[4:], 192000)
	for i, v := range map[int]float64{0: math.Inf(1), 1: math.NaN()} {
		binary.LittleEndian.PutUint32(b[16+i*4:], math.Float32bits(float32(v)))
	}
	os.WriteFile(vizShmPath, b, 0o666)
	for _, mode := range []string{"level", "spectrum", "pulse"} {
		v := &visualizer{tap: tap}
		v.analyze(VizSettings{Mode: mode})
		if math.IsNaN(v.refDB) || v.refDB > 60 {
			t.Errorf("%s: level %v", mode, v.refDB)
		}
	}
	os.Truncate(vizShmPath, 0)
	if rate := tap.last(got[:]); rate != 48000 || got != [4]float32{} || tap.pos() != 0 {
		t.Fatalf("shortened: %d %v", rate, got)
	}
	os.WriteFile(vizShmPath+".x", b, 0o666)
	os.Remove(vizShmPath)
	if err := os.Symlink(vizShmPath+".x", vizShmPath); err != nil {
		t.Fatal(err)
	}
	if reopenTap(tap) != nil {
		t.Fatal("link followed")
	}
}

// The sound settings' file is the daemon's own: a link another user planted under its name is replaced, not followed.
func TestEqFileLink(t *testing.T) {
	p := filepath.Join(t.TempDir(), "eq")
	os.WriteFile(p+".victim", []byte("keep"), 0o600)
	if err := os.Symlink(p+".victim", p); err != nil {
		t.Fatal(err)
	}
	if err := newEqWriter(nil, p).write(eqParams{}, true); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(p)
	if b, _ := os.ReadFile(p + ".victim"); err != nil || !fi.Mode().IsRegular() || string(b) != "keep" {
		t.Fatalf("%v %v %q", fi, err, b)
	}
}
