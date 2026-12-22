package main

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Erlaubte Gegenstellen des Sprachassistenten. Wyoming kennt keine Anmeldung; wer sich verbinden darf, bekommt den Ton
// des Mikrofons. Quelle ist deshalb nur, was eine angemeldete Sitzung eingestellt hat:
//   - Voice.Allow (/api/settings/voice geht nur mit Sitzung, nie mit API-Schlüssel), sonst
//   - der Rechner aus der URL von Home Assistant (/api/settings/homeAssistant, ebenfalls nur mit Sitzung), aber nur,
//     wenn er als IP-Adresse dasteht. Schleife, Link-lokal, Multicast und unbestimmte Adressen zählen dabei nicht.
// Namen löst afterpartyd hier nie auf: Eine gefälschte DNS- oder mDNS-Antwort brächte sonst bei jedem Start still eine
// fremde Adresse in die Liste. Steht ein Name in der URL, löst die Oberfläche ihn auf Wunsch einmal auf
// (/api/voice/ha-address), zeigt die Adressen, und der Nutzer übernimmt sie als erlaubte Adresse.
// Ohne Liste bleibt der Port zu. Aufrufe mit API-Schlüssel ändern sie nie.

type lookupFn func(ctx context.Context, host string) ([]netip.Addr, error)

func resolveAllow(s Settings) []netip.Addr {
	if s.Voice.Allow != "" {
		var out []netip.Addr
		for _, a := range splitAllow(s.Voice.Allow) {
			if ip, err := netip.ParseAddr(a); err == nil {
				out = append(out, ip.Unmap())
			}
		}
		return out
	}
	u, err := url.Parse(strings.TrimSpace(s.HA.URL))
	if err != nil {
		return nil
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && usableHA(ip.Unmap()) {
		return []netip.Addr{ip.Unmap()}
	}
	return nil
}

// haAddresses löst den Rechner aus der URL von Home Assistant auf (nur auf Wunsch der Oberfläche; das Ergebnis wird
// angezeigt, nicht gespeichert).
func haAddresses(haURL string, lookup lookupFn) ([]netip.Addr, error) {
	u, err := url.Parse(strings.TrimSpace(haURL))
	if err != nil || u.Hostname() == "" {
		return nil, uiErrorf("set the Home Assistant URL first", "Zuerst die URL von Home Assistant eintragen")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ips, err := lookup(ctx, u.Hostname())
	if err != nil {
		return nil, uiErrorf("%s not found: %v", "%s nicht gefunden: %v", u.Hostname(), err)
	}
	var out []netip.Addr
	for _, ip := range ips {
		if ip = ip.Unmap(); usableHA(ip) && !slices.Contains(out, ip) {
			out = append(out, ip)
		}
	}
	if len(out) == 0 {
		return nil, uiErrorf("%s has no usable address", "%s hat keine brauchbare Adresse", u.Hostname())
	}
	return out, nil
}

// usableHA: Adresse, unter der Home Assistant im Netz erreichbar sein kann.
func usableHA(ip netip.Addr) bool {
	return ip.IsValid() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() &&
		!ip.IsMulticast() && !ip.IsUnspecified() && !ip.IsInterfaceLocalMulticast()
}

// refreshAllow bestimmt die erlaubten Gegenstellen neu (beim Anwenden der Einstellungen).
func (v *voiceSat) refreshAllow() {
	s := v.a.st.Snapshot()
	ips := resolveAllow(s)
	if s.Voice.Allow == "" && len(ips) > 0 {
		logf("Voice assistant: allowed is Home Assistant from its URL (%s)", addrList(ips))
	}
	v.allowIPs.Store(&ips)
}

func (v *voiceSat) allowList() []netip.Addr {
	if p := v.allowIPs.Load(); p != nil {
		return *p
	}
	v.refreshAllow()
	return *v.allowIPs.Load()
}

// ready: eingeschaltet, Mikrofon gewählt und eine erlaubte Gegenstelle bekannt.
func (v *voiceSat) ready(set VoiceSettings) bool {
	return set.Enabled && set.Mic != "" && len(v.allowList()) > 0
}

// allowed: Gegenstelle ist erlaubt.
func (v *voiceSat) allowed(addr net.Addr) bool {
	ap, err := netip.ParseAddrPort(addr.String())
	if err != nil {
		return false
	}
	for _, ip := range v.allowList() {
		if ip == ap.Addr().Unmap() {
			return true
		}
	}
	return false
}

func addrList(l []netip.Addr) string {
	s := make([]string, len(l))
	for i, a := range l {
		s[i] = a.String()
	}
	return strings.Join(s, ", ")
}

func splitAllow(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
}

func lookupHost(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}
