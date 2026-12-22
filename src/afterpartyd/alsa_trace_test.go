package main

import (
	"bytes"
	"testing"
)

// Die Ablaufmeldungen der Hersteller-libasound fallen weg, auch wenn sie zerstückelt ankommen; echte Fehler bleiben.
func TestAlsaTraceFilter(t *testing.T) {
	var out bytes.Buffer
	f := &alsaTraceFilter{w: &out}
	in := "dsnoop<dsp_dsnoop>: Read 256 frames from hardware. Device hw ptr: 26112. Dsnoop hw ptr: 26112, appl ptr 26112\n" +
		"arecord: pcm_read:2032: read error: Input/output error\n" +
		"dmix<volmix_ladspa>: Mix 256 frames. Difference 512. Start-threshold\n"
	for i := 0; i < len(in); i += 7 {
		f.Write([]byte(in[i:min(i+7, len(in))]))
	}
	if out.String() != "arecord: pcm_read:2032: read error: Input/output error\n" {
		t.Fatalf("%q", out.String())
	}
}
