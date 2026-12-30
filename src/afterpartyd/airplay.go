package main

import (
	"bufio"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Titel von AirPlay: shairport-sync schreibt Metadaten in die Pipe /run/shairport-sync-metadata (shairport.sh).
// Jedes Element: <item><type>HEX</type><code>HEX</code><length>N</length>[<data encoding="base64">B64</data>]</item>.
// Gebraucht werden core/minm (Titel), core/asar (Interpret), core/asal (Album) und ssnc/pend (Wiedergabe beendet).
// Die Pipe wird lesend und schreibend geöffnet: so blockiert das Öffnen nicht und sie bleibt bestehen,
// auch wenn shairport-sync neu startet.

var airplayPipe = filepath.Join(runDir, "shairport-sync-metadata")

var (
	apType = regexp.MustCompile(`<type>([0-9a-f]{8})</type><code>([0-9a-f]{8})</code><length>(\d+)</length>`)
)

type airplayItem struct {
	Type, Code string
	Data       []byte
}

// parseAirplayMeta liest Elemente aus dem Strom und ruft f für jedes auf.
func parseAirplayMeta(r *bufio.Reader, f func(airplayItem)) error {
	var cur *airplayItem
	var b64 strings.Builder
	inData := false
	for {
		line, err := shortLine(r)
		if line == "" && err != nil {
			return err
		}
		line = strings.TrimRight(line, "\r\n")
		if m := apType.FindStringSubmatch(line); m != nil {
			t, _ := hex.DecodeString(m[1])
			c, _ := hex.DecodeString(m[2])
			n, _ := strconv.Atoi(m[3])
			cur = &airplayItem{Type: string(t), Code: string(c)}
			if n == 0 {
				f(*cur)
				cur = nil
			}
			continue
		}
		if cur == nil {
			continue
		}
		if strings.HasPrefix(line, `<data encoding="base64">`) {
			inData = true
			b64.Reset()
			line = strings.TrimPrefix(line, `<data encoding="base64">`)
		}
		if inData {
			end := strings.Contains(line, "</data>")
			if b64.Len() > airplayMaxLine {
				cur, inData = nil, false
				continue
			}
			b64.WriteString(strings.TrimSuffix(strings.TrimSpace(strings.Split(line, "</data>")[0]), "\n"))
			if end {
				cur.Data, _ = base64.StdEncoding.DecodeString(b64.String())
				f(*cur)
				cur, inData = nil, false
			}
		}
	}
}

// openAirplayPipe: the pipe belongs to AirPlay's user (0 = root), who writes it. /run is open to all: anything else under
// that name goes.
func openAirplayPipe(uid int) (*os.File, error) {
	if fi, err := os.Lstat(airplayPipe); err == nil {
		st, ok := fi.Sys().(*syscall.Stat_t)
		if fi.Mode()&os.ModeNamedPipe == 0 || !ok || int(st.Uid) != uid && int(st.Uid) != os.Geteuid() {
			os.RemoveAll(airplayPipe)
		}
	}
	syscall.Mkfifo(airplayPipe, 0o644)
	if uid > 0 {
		os.Lchown(airplayPipe, uid, -1)
	}
	return os.OpenFile(airplayPipe, os.O_RDWR|syscall.O_NOFOLLOW, 0)
}

// airplayMaxLine: longer lines and values are no titles (covers are off). The writer may have been taken over.
const airplayMaxLine = 64 << 10

// shortLine reads a line; of one that is too long, only the start.
func shortLine(r *bufio.Reader) (string, error) {
	var b []byte
	for {
		p, err := r.ReadSlice('\n')
		if len(b) < airplayMaxLine {
			b = append(b, p...)
		}
		if err != bufio.ErrBufferFull {
			return string(b), err
		}
	}
}

func (a *app) readAirplayMeta() {
	for {
		fh, err := openAirplayPipe(sourceUID(a.cfg, "airplay"))
		if err != nil {
			time.Sleep(10 * time.Second)
			continue
		}
		parseAirplayMeta(bufio.NewReader(fh), func(it airplayItem) {
			key := map[string]string{"core/minm": "title", "core/asar": "artist", "core/asal": "album"}[it.Type+"/"+it.Code]
			switch {
			case key != "":
				a.src.mu.Lock()
				st := "playing"
				if s := a.src.s["airplay"]; s != nil {
					st = s.State
				}
				a.src.mu.Unlock()
				a.src.Update("airplay", st, map[string]string{key: string(it.Data)})
			case it.Type == "ssnc" && it.Code == "pend": // Wiedergabe beendet
				a.src.Update("airplay", "idle", nil)
			}
		})
		fh.Close()
		time.Sleep(time.Second)
	}
}
