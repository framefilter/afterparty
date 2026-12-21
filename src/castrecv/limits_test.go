package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"sync"
	"testing"
	"time"
)

// SEC-9: Ein Rahmen über 64 KiB wird abgelehnt, bevor Speicher dafür belegt wird (Cast-Nachrichten sind klein).
func TestReadFrameCap(t *testing.T) {
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], maxFrame+1)
	if _, err := readFrame(bytes.NewReader(hdr[:])); err == nil {
		t.Fatal("übergroßer Rahmen angenommen")
	}
}

// flakyListener: ein vorübergehender Fehler beim Annehmen, danach echte Verbindungen.
type flakyListener struct {
	net.Listener
	once sync.Once
}

func (f *flakyListener) Accept() (net.Conn, error) {
	var first bool
	f.once.Do(func() { first = true })
	if first {
		return nil, errors.New("too many open files")
	}
	return f.Listener.Accept()
}

func TestServeSurvivesAndCapsConnections(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &server{conns: map[*conn]bool{}}
	go s.serve(&flakyListener{Listener: ln})
	defer ln.Close()
		}
	}
	s.mu.Lock()
	s.mu.Unlock()
	}
	}
	}
}
