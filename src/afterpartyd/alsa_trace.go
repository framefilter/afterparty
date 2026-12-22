package main

import (
	"bytes"
	"io"
	"regexp"
)

// alsaTraceFilter lässt die Ablaufmeldungen weg, die die libasound mancher Hersteller ständig auf stderr schreibt
// ("dsnoop<…>: Read 256 frames from hardware. …", "dmix<…>: Mix … Difference …"; Invoke: zwei je Sekunde), und
// gibt alles andere zeilenweise weiter. Gegenstück zu bin/alsa-quiet für Programme, die afterpartyd selbst startet.
type alsaTraceFilter struct {
	w    io.Writer
	part []byte
}

var alsaTrace = regexp.MustCompile(`^(dsnoop<[^>]*>: Read [0-9]+ frames from hardware\.|dmix<[^>]*>: Mix .*\. Difference [0-9]+)`)

func (f *alsaTraceFilter) Write(p []byte) (int, error) {
	f.part = append(f.part, p...)
	for {
		i := bytes.IndexByte(f.part, '\n')
		if i < 0 {
			break
		}
		line := f.part[:i+1]
		if !alsaTrace.Match(line) {
			f.w.Write(line)
		}
		f.part = f.part[i+1:]
	}
	if len(f.part) > 4096 { // überlange Zeile ohne Ende: weitergeben statt sammeln
		f.w.Write(f.part)
		f.part = nil
	}
	return len(p), nil
}
