package main

import (
	"log"
	"net"
	"slices"
	"time"

	"github.com/grandcat/zeroconf"
)

// advertise hält die Anmeldung im Netz (mDNS) auf dem Stand der Adressen, bis stop geschlossen wird: castrecv startet
// auch ohne WLAN, und die Adresse kann wechseln.
func advertise(stop <-chan struct{}, every time.Duration, ips func() []string, reg func([]string) (func(), error)) {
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
}

// ifaceIPs: IPv4-Adressen der Schnittstelle name (leer oder nicht vorhanden: aller aktiven) und die Schnittstellen dazu.
func ifaceIPs(name string) (out []string, ifs []net.Interface) {
	if i, err := net.InterfaceByName(name); err == nil {
		ifs = []net.Interface{*i}
	} else {
		all, _ := net.Interfaces()
		for _, i := range all {
			if i.Flags&net.FlagUp != 0 && i.Flags&net.FlagMulticast != 0 && i.Flags&net.FlagLoopback == 0 {
				ifs = append(ifs, i)
			}
		}
	}
	for _, i := range ifs {
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
				out = append(out, n.IP.String())
			}
		}
	}
	slices.Sort(out)
	return out, ifs
}

// announceCast meldet den Lautsprecher als Chromecast an, unter einem eigenen Rechnernamen (id).
func announceCast(iface, name, id string, port int) {
	txt := []string{"id=" + id, "cd=" + id, "rm=", "ve=05", "md=Chromecast Audio", "ic=/setup/icon.png",
		"fn=" + name, "ca=4", "st=0", "bs=" + id[:12], "nf=1", "rs="}
	last := ""
	advertise(nil, 5*time.Second, func() []string { ips, _ := ifaceIPs(iface); return ips }, func(ips []string) (func(), error) {
		_, ifs := ifaceIPs(iface)
		srv, err := zeroconf.RegisterProxy("HK-Invoke-"+id, "_googlecast._tcp", "local.", port, id, ips, txt, ifs)
		if err != nil {
			if err.Error() != last { // nicht alle 5 s dieselbe Zeile
				last = err.Error()
				log.Printf("mDNS: %v", err)
			}
			return nil, err
		}
		last = ""
		log.Printf("mDNS: announced as %q, id %s, addresses %v, port %d", name, id, ips, port)
		return srv.Shutdown, nil
	})
}
