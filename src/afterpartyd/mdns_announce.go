package main

import (
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/grandcat/zeroconf"
)

// Ankündigungen im Netz (mDNS). Afterparty startet auch ohne WLAN, und der Router kann eine andere Adresse vergeben:
// angemeldet wird, sobald es eine Adresse gibt, und nach jedem Wechsel neu. Der Rechnername kommt nicht vom System:
// Harmans heißt auf jedem Lautsprecher "podium", zwei im Netz zeigten sonst auf dieselbe Adresse.

// announceHost: eigener Name je Lautsprecher aus der MAC-Adresse, gleich dem Namen des ESPHome-Geräts.
func announceHost(mac string) string {
	hex := strings.ToLower(strings.ReplaceAll(mac, ":", ""))
	return "afterparty-" + hex[max(0, len(hex)-6):]
}

// announce meldet einen Dienst an; die Rückgabe meldet ihn ab.
func announce(instance, service, host string, port int, txt []string) func() {
	last := ""
	return keepAnnounced(5*time.Second, announceIPs, func(ips []string) (func(), error) {
		srv, err := zeroconf.RegisterProxy(instance, service, "local.", port, host, ips, txt, mdnsIfaces())
		if err != nil {
			if err.Error() != last { // nicht alle 5 s dieselbe Zeile
				last = err.Error()
				logf("mDNS (%s): %v", service, err)
			}
			return nil, err
		}
		last = ""
		return srv.Shutdown, nil
	})
}

// keepAnnounced hält die Anmeldung auf dem Stand der Adressen, bis die Rückgabe aufgerufen wird.
func keepAnnounced(every time.Duration, ips func() []string, reg func([]string) (func(), error)) func() {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		var cur []string
		var un func()
		drop := func() {
			if un != nil {
				un()
			}
			un, cur = nil, nil
		}
		defer drop()
		for {
			if now := ips(); !slices.Equal(now, cur) {
				drop()
				if len(now) > 0 {
					if u, err := reg(now); err == nil {
						un, cur = u, now
					}
				}
			}
			select {
			case <-stop:
				return
			case <-time.After(every):
			}
		}
	}()
	return sync.OnceFunc(func() { close(stop); <-done })
}

// announceIPs: IPv4-Adressen der WLAN-Schnittstelle; gibt es sie nicht (anderes Gerät), die aller aktiven.
func announceIPs() []string {
	ifs := mdnsIfaces()
	if ifs == nil {
		all, _ := net.Interfaces()
		for _, i := range all {
			if i.Flags&net.FlagUp != 0 && i.Flags&net.FlagMulticast != 0 && i.Flags&net.FlagLoopback == 0 {
				ifs = append(ifs, i)
			}
		}
	}
	var out []string
	for _, i := range ifs {
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
				out = append(out, n.IP.String())
			}
		}
	}
	slices.Sort(out)
	return out
}
