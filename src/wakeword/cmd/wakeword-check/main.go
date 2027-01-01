// wakeword-check prüft frisch geladene Modelle für das Aktivierungswort, bevor sie ins Paket kommen. Die Modelle
// kommen ungeprüft aus dem Netz (neueste Fassung) und gelten als fremde Eingabe: Beschreibung (<name>.json im Format
// von microWakeWord) lesbar, Modell (<name>.tflite) lädt (der Lader prüft alle Grenzen), zwei Sekunden Stille ohne
// Treffer, die Beispiele des eigenen Worts (<clips>/<name>_*.wav) werden erkannt, alle anderen Beispiele (andere Wörter,
// Sprache) nicht. Bricht mit Fehlercode ab, wenn eins davon nicht stimmt.
//
//	wakeword-check [-clips <Verzeichnis mit WAV, 16 kHz mono 16 bit>] <Verzeichnis> <Name>...
package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"afterparty/wakeword"
)

type manifest struct {
	Type     string `json:"type"`
	WakeWord string `json:"wake_word"`
	Model    string `json:"model"`
	Version  int    `json:"version"`
	Micro    struct {
		Cutoff float64 `json:"probability_cutoff"`
		Window int     `json:"sliding_window_size"`
	} `json:"micro"`
}

func check(dir, name, clips string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		return "", err
	}
	var m manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return "", fmt.Errorf("Beschreibung: %w", err)
	}
	if m.Type != "micro" || m.WakeWord == "" || m.Model != name+".tflite" || m.Micro.Cutoff <= 0 || m.Micro.Cutoff >= 1 ||
		m.Micro.Window < 1 {
		return "", fmt.Errorf("Beschreibung unbrauchbar: %+v", m)
	}
	raw, err := os.ReadFile(filepath.Join(dir, m.Model))
	if err != nil {
		return "", err
	}
	// zuletzt mit der eigenen Schwelle; davor mit der niedrigsten, die sich in Home Assistant wählen lässt
	if _, _, err := try(raw, name, clips, min(m.Micro.Cutoff, wakeword.CutoffVery), m.Micro.Window); err != nil {
		return "", fmt.Errorf("empfindlichste Stufe: %w", err)
	}
	pos, neg, err := try(raw, name, clips, m.Micro.Cutoff, m.Micro.Window)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s: %q, Version %d, Schwelle %.2f, Fenster %d, erkannt %d von %d eigenen Beispielen, "+
		"0 von %d fremden", name, m.WakeWord, m.Version, m.Micro.Cutoff, m.Micro.Window, pos, pos, neg), nil
}

// try: ein Modell mit dieser Schwelle: lädt, läuft, schweigt in Stille und besteht die Beispiele.
func try(raw []byte, name, clips string, cutoff float64, window int) (int, int, error) {
	det, err := wakeword.NewDetector(name, raw, cutoff, window)
	if err != nil {
		return 0, 0, fmt.Errorf("Modell: %w", err)
	}
	hit, err := det.Feed(make([]int16, 2*wakeword.SampleRate))
	if err != nil {
		return 0, 0, fmt.Errorf("Modell läuft nicht: %w", err)
	}
	if hit {
		return 0, 0, fmt.Errorf("Modell meldet in Stille einen Treffer")
	}
	return checkClips(det, name, clips)
}

// checkClips: eigene Beispiele müssen erkannt werden, fremde nie. Jedes Beispiel läuft nach 1 s Ruhe in den drei
// Lagen zum Modellschritt (je 10 ms versetzt), wie Sprache im Betrieb beliebig dazu liegt: eigene Beispiele zählen
// als erkannt, wenn mindestens zwei der drei Lagen treffen (die Beispiele liegen teils knapp an der Schwelle).
// Liefert die Anzahl eigener und fremder Beispiele.
func checkClips(det *wakeword.Detector, name, dir string) (int, int, error) {
	if dir == "" {
		return 0, 0, nil
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.wav"))
	pos, neg := 0, 0
	for _, f := range files {
		own := strings.HasPrefix(filepath.Base(f), name+"_")
		hits, err := hears(det, f)
		if err != nil {
			return 0, 0, err
		}
		if own && hits < 2 || !own && hits > 0 {
			return 0, 0, fmt.Errorf("Beispiel %s: in %d von 3 Lagen erkannt, eigenes Wort: %v", filepath.Base(f), hits, own)
		}
		if own {
			pos++
		} else {
			neg++
		}
	}
	return pos, neg, nil
}

// hears: in wie vielen der drei Lagen das Beispiel erkannt wird (1 s Ruhe plus 0/10/20 ms, das Beispiel, 0,5 s Ruhe,
// in Blöcken wie vom Mikrofon).
func hears(det *wakeword.Detector, file string) (int, error) {
	clip, err := readWav(file)
	if err != nil {
		return 0, err
	}
	hits := 0
	for phase := range 3 {
		det.Reset()
		s := make([]int16, wakeword.SampleRate+phase*wakeword.StepSamples)
		s = append(append(s, clip...), make([]int16, wakeword.SampleRate/2)...)
		got := false
		for len(s) > 0 {
			n := min(len(s), 1024)
			hit, err := det.Feed(s[:n])
			if err != nil {
				return 0, err
			}
			got = got || hit
			s = s[n:]
		}
		if got {
			hits++
		}
	}
	return hits, nil
}

// readWav liest PCM 16 kHz, mono, 16 bit (Kapitel "fmt " und "data").
func readWav(file string) ([]int16, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, errors.New(file + ": kein WAV")
	}
	fmtOK := false
	for p := 12; p+8 <= len(b); {
		id, n := string(b[p:p+4]), int(binary.LittleEndian.Uint32(b[p+4:]))
		body := b[p+8 : min(len(b), p+8+n)]
		switch {
		case id == "fmt " && len(body) >= 16:
			fmtOK = binary.LittleEndian.Uint16(body) == 1 && binary.LittleEndian.Uint16(body[2:]) == 1 &&
				binary.LittleEndian.Uint32(body[4:]) == wakeword.SampleRate && binary.LittleEndian.Uint16(body[14:]) == 16
		case id == "data" && fmtOK:
			s := make([]int16, len(body)/2)
			for i := range s {
				s[i] = int16(binary.LittleEndian.Uint16(body[2*i:]))
			}
			return s, nil
		}
		p += 8 + n + n%2
	}
	return nil, errors.New(file + ": kein PCM mit 16 kHz, mono, 16 bit")
}

func main() {
	clips := flag.String("clips", "", "Verzeichnis mit Beispielen <wort>_N.wav und fremder Sprache")
	flag.Parse()
	if flag.NArg() < 2 {
		fmt.Fprintln(os.Stderr, "wakeword-check [-clips <Verzeichnis>] <Verzeichnis> <Name>...")
		os.Exit(2)
	}
	for _, name := range flag.Args()[1:] {
		s, err := check(flag.Arg(0), name, *clips)
		if err != nil {
			fmt.Fprintf(os.Stderr, "FEHLER: %s: %v\n", name, err)
			os.Exit(1)
		}
		fmt.Println(s)
	}
}
