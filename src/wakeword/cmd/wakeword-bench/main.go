// wakeword-bench: Erkennung auf dem Gerät messen. Liest Ton (16 kHz, 16 bit, mono) von stdin, meldet Treffer mit
// Zeitpunkt und am Ende Dauer, Rechenzeit und Anteil an einem Kern. Für Messungen, nicht für den Betrieb:
//
//	arecord -D afterparty_wake -f S16_LE -r 16000 -c 1 -t raw | wakeword-bench -model hey_jarvis.tflite
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"syscall"
	"time"

	"afterparty/wakeword"
)

func cpuTime() time.Duration {
	var ru syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

func main() {
	model := flag.String("model", "hey_jarvis.tflite", "Modelldatei")
	cutoff := flag.Float64("cutoff", 0.97, "Schwelle")
	window := flag.Int("window", 5, "Fenster (Modellschritte)")
	verbose := flag.Bool("v", false, "jede Sekunde den Höchstwert ausgeben")
	flag.Parse()
	b, err := os.ReadFile(*model)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	d, err := wakeword.NewDetector(*model, b, *cutoff, *window)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	buf := make([]byte, 2048)
	s := make([]int16, 1024)
	var n, hits int
	var peak, energy float64
	c0, t0 := cpuTime(), time.Now()
	for {
		if _, err := io.ReadFull(os.Stdin, buf); err != nil {
			break
		}
		for i := range s {
			s[i] = int16(binary.LittleEndian.Uint16(buf[2*i:]))
			energy += float64(s[i]) * float64(s[i])
		}
		hit, err := d.Feed(s)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		n += len(s)
		peak = max(peak, d.Last)
		if hit {
			hits++
			fmt.Printf("%8.2f s  erkannt\n", float64(n)/wakeword.SampleRate)
		}
		if *verbose && n%wakeword.SampleRate < len(s) {
			db := 10 * math.Log10(energy/wakeword.SampleRate/(32768*32768)+1e-12)
			fmt.Printf("%8.2f s  Höchstwert %.3f  Pegel %.1f dBFS\n", float64(n)/wakeword.SampleRate, peak, db)
			peak, energy = 0, 0
		}
	}
	audio := float64(n) / wakeword.SampleRate
	cpu := cpuTime() - c0
	fmt.Printf("Ton %.1f s, Treffer %d, Rechenzeit %.2f s (%.2f %% eines Kerns), Laufzeit %.1f s\n", audio, hits,
		cpu.Seconds(), 100*cpu.Seconds()/max(audio, 1e-9), time.Since(t0).Seconds())
}
