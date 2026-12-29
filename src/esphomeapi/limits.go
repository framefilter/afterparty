package esphomeapi

import (
	"net"
	"time"
)

// Connections that have not shown the device's key: still in the handshake, or plain ones to a device without a key. A
// key on the device alone proves nothing about the client, so a connection leaves this group only with its first
// message encrypted with that key (a finished handshake is not enough, see serveConn). Anybody in the network can open such connections; without a limit they use up the files and memory of the
// whole daemon (alarms, web page). Connections with the key are never counted and never closed for others.
const (
	maxUnproven     = 16
	maxUnprovenPerA = 4 // per address, so that one device cannot take the places of all others
	logRefusedEvery = time.Minute
)

// admit takes a new connection in. An address with no place left is refused (nil). With all places taken the oldest
// unproven connection goes, not the new one: a real handshake takes far less than a second.
func (s *Server) admit(nc net.Conn) *Conn {
	c := newConn(nc)
	s.mu.Lock()
	var oldest *Conn
	n := 0
	for o := range s.unproven {
		if o.Remote == c.Remote {
			n++
		}
		if oldest == nil || o.since.Before(oldest.since) {
			oldest = o
		}
	}
	refused := n >= maxUnprovenPerA
	report := refused && time.Since(s.refusedAt) > logRefusedEvery
	if report {
		s.refusedAt = time.Now()
	}
	if len(s.unproven) < maxUnproven || refused {
		oldest = nil
	} else {
		delete(s.unproven, oldest)
	}
	if !refused {
		c.since = time.Now()
		s.unproven[c] = true
	}
	s.mu.Unlock()
	if oldest != nil {
		oldest.nc.Close() // not Close: its lock may be held by a write to a client that does not read
	}
	if report {
		s.logf("ESPHome API: too many unfinished connections from %s, refused", c.Remote)
	}
	if refused {
		nc.Close()
		return nil
	}
	return c
}

// proven: c has shown the key, or is gone.
func (s *Server) proven(c *Conn) {
	s.mu.Lock()
	delete(s.unproven, c)
	s.mu.Unlock()
}
