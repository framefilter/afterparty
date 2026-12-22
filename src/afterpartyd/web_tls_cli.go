package main

import "fmt"

// webTLSMode: HTTPS-Art der Weboberfläche, wie der Dienst sie beim Start aus der config liest (newHTTPS): "on",
// "acme" oder "off", dazu der HTTPS-Port. Für install.sh (-web-tls), damit kein zweiter Leser in der Shell entscheidet,
// ob das Passwort verschlüsselt geht.
func webTLSMode(c *shellConfig) (mode, port string) {
	mode = c.Get("WEB_TLS", "")
	if mode != "on" && mode != "acme" {
		mode = "off"
	}
	return mode, c.Get("WEB_TLS_PORT", "443")
}

// printWebTLS: "-web-tls" gibt "<Art> <Port>" aus und ändert nichts.
func printWebTLS(cfgPath string) error {
	mode, port := webTLSMode(&shellConfig{path: cfgPath})
	_, err := fmt.Printf("%s %s\n", mode, port)
	return err
}
