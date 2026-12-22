package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// HTTPS (optional, WEB_TLS="on"): afterpartyd erzeugt einmal ein eigenes Zertifikat (ECDSA P-256, 10 Jahre) für den
// DHCP-Namen (<name>.lan, <name>.local) und die Adressen des Lautsprechers und legt es unter /data/afterparty/web-tls.*
// ab. Der Browser warnt beim ersten Besuch (selbst signiert); danach ist die Verbindung verschlüsselt, auch das
// Passwort. Der HTTP-Port leitet dann auf HTTPS um.

func ensureCert(dir, host string) (tls.Certificate, error) {
	crt, key := filepath.Join(dir, "web-tls.crt"), filepath.Join(dir, "web-tls.key")
	if c, err := tls.LoadX509KeyPair(crt, key); err == nil {
		return c, nil
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	tpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: host, Organization: []string{"Afterparty"}},
		NotBefore:    time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(10, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:    []string{host, host + ".lan", host + ".local", "localhost"},
	}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ip, _, err := net.ParseCIDR(a.String()); err == nil {
				tpl.IPAddresses = append(tpl.IPAddresses, ip)
			}
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &priv.PublicKey, priv)
	if err != nil {
		return tls.Certificate{}, err
	}
	kb, _ := x509.MarshalECPrivateKey(priv)
	// neue Datei mit 600 und umbenennen: WriteFile behielte die Rechte einer vorhandenen (lesbaren) Datei
	tmp := key + ".new"
	os.Remove(tmp)
	if err := os.WriteFile(tmp, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600); err != nil {
		return tls.Certificate{}, err
	}
	if err := os.Rename(tmp, key); err != nil {
		return tls.Certificate{}, err
	}
	os.WriteFile(crt, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
	logf("Web interface: self-signed certificate for %s created", host)
	return tls.LoadX509KeyPair(crt, key)
}
