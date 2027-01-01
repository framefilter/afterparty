package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Search for the Music Assistant server (services/sendspin.sh: afterpartyd -find-sendspin), for a speaker without
// SENDSPIN_SERVER: sendspin-cli is built without mDNS and needs an address. The last one found is kept, so that the player also
// starts when the search finds nothing for once (mDNS gets lost in some Wi-Fi networks).

type sendspinFinder struct {
	file   string // the server found last, "host:port"
	search func() ([]foundService, error)
	pause  time.Duration
	tries  int // searches without a result before the kept address is used
}

func newSendspinFinder() *sendspinFinder {
	return &sendspinFinder{file: filepath.Join(dataDir, "sendspin-server"), pause: 10 * time.Second, tries: 3,
		search: func() ([]foundService, error) { return discover("sendspin") }}
}

// kept: the address from last time, only if it looks like one.
func (f *sendspinFinder) kept() string {
	b, _ := os.ReadFile(f.file)
	s := strings.TrimSpace(string(b))
	host, port, err := net.SplitHostPort(s)
	if n, e := strconv.Atoi(port); err != nil || e != nil || n < 1 || n > 65535 || net.ParseIP(host) == nil {
		return ""
	}
	return s
}

// find waits until there is a server. With several, the one from last time stays; otherwise the first by name.
func (f *sendspinFinder) find(say io.Writer) string {
	last, parent := f.kept(), os.Getppid()
	for n := 1; ; n++ {
		if os.Getppid() != parent { // the service was stopped while we searched
			return ""
		}
		found, err := f.search()
		var addrs []string
		for _, s := range found {
			addrs = append(addrs, s.addr())
		}
		switch {
		case last != "" && slices.Contains(addrs, last):
			return last
		case len(addrs) > 0 && (last == "" || n >= f.tries): // one lost answer does not replace a known server
			os.WriteFile(f.file+".new", []byte(addrs[0]+"\n"), 0o600)
			os.Rename(f.file+".new", f.file)
			return addrs[0]
		case last != "" && n >= f.tries:
			fmt.Fprintf(say, "sendspin: no server answers the search, trying the one from last time (%s)\n", last)
			return last
		case n == 1 && err != nil:
			fmt.Fprintf(say, "sendspin: search for a server: %v\n", err)
		case n == 1:
			fmt.Fprintln(say, "sendspin: no Music Assistant server found yet, still searching")
		}
		if n > f.tries { // perhaps there is no Music Assistant here: once a minute is enough
			time.Sleep(5 * f.pause)
		}
		time.Sleep(f.pause)
	}
}

// findSendspinCommand prints the address for services/sendspin.sh.
func findSendspinCommand() int {
	addr := newSendspinFinder().find(os.Stderr)
	if addr == "" {
		return 1
	}
	fmt.Println(addr)
	return 0
}

// sendspinMoved notices a server that got a new address (without SENDSPIN_SERVER): the player keeps trying the old one. Away
// for sendspinAway and found elsewhere: the player starts again and takes the new address.
type sendspinMoved struct {
	cfg     *shellConfig
	find    *sendspinFinder
	restart func(name string) error
	now     func() time.Time
	since   time.Time // not connected since
	busy    atomic.Bool
}

const sendspinAway = 2 * time.Minute

func newSendspinMoved(c *shellConfig) *sendspinMoved {
	return &sendspinMoved{cfg: c, find: newSendspinFinder(), restart: restartService, now: time.Now}
}

func (m *sendspinMoved) seen(online bool) {
	switch now := m.now(); {
	case online:
		m.since = time.Time{}
	case m.since.IsZero():
		m.since = now
	case now.Sub(m.since) >= sendspinAway && m.cfg.Get("SENDSPIN_SERVER", "") == "" && m.busy.CompareAndSwap(false, true):
		m.since = now // the next search not before sendspinAway is over again
		go func() {
			defer m.busy.Store(false)
			m.look()
		}()
	}
}

func (m *sendspinMoved) look() {
	last := m.find.kept()
	var found []foundService
	for n := 0; n < m.find.tries; n++ { // as in find: not on the strength of one answer
		var err error
		found, err = m.find.search()
		if err != nil || len(found) == 0 || slices.ContainsFunc(found, func(s foundService) bool { return s.addr() == last }) {
			return
		}
		time.Sleep(m.find.pause)
	}
	logf("Sendspin: the server is not at %s any more but at %s, starting the player again", last, found[0].addr())
	logErr("Sendspin", m.restart("sendspin"))
}

func (s foundService) addr() string { return net.JoinHostPort(s.Host, strconv.Itoa(s.Port)) }
