package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"relsign/release"
)

// buildManifest: relsign manifest ... <paket>... (Paketname afterparty-<version>-<ziel>.tar.gz, .sig daneben)
func buildManifest(args []string) error {
	fs := flag.NewFlagSet("manifest", flag.ContinueOnError)
	ch := fs.String("channel", "", "stable oder beta")
	ver := fs.String("version", "", "Version der Pakete")
	title := fs.String("title", "", "Titel")
	notesFile := fs.String("notes-file", "", "Release-Text (Markdown)")
	relURL := fs.String("release-url", "", "Seite des Releases")
	base := fs.String("base-url", "", "Adresse, unter der die Pakete liegen")
	out := fs.String("o", "manifest.json", "Ausgabe")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c := release.Channel{Channel: *ch, Version: *ver, Title: *title, ReleaseURL: *relURL, Packages: map[string]release.ChannelPackage{}}
	if *notesFile != "" {
		b, err := os.ReadFile(*notesFile)
		if err != nil {
			return err
		}
		c.Notes = string(b)
	}
	prefix := "afterparty-" + *ver + "-"
	for _, p := range fs.Args() {
		name := filepath.Base(p)
		target, ok := strings.CutSuffix(strings.TrimPrefix(name, prefix), ".tar.gz")
		if !strings.HasPrefix(name, prefix) || !ok || target == "" {
			return fmt.Errorf("%s: name is not %s<target>.tar.gz", name, prefix)
		}
		if _, err := os.Stat(p + ".sig"); err != nil {
			return fmt.Errorf("%s: signature missing (sign the packages first)", name)
		}
		st, err := os.Stat(p)
		if err != nil {
			return err
		}
		d, err := digest(p)
		if err != nil {
			return err
		}
		u := strings.TrimSuffix(*base, "/") + "/" + name
		c.Packages[target] = release.ChannelPackage{URL: u, Sig: u + ".sig", SHA256: d, Size: st.Size()}
	}
	b, err := release.EncodeChannel(c)
	if err != nil {
		return err
	}
	return os.WriteFile(*out, b, 0o644)
}

// manifestSig: sign-manifest <schlüssel> <datei> | verify-manifest <öffentlich> <datei> <kanal>
func manifestSig(args []string) error {
	if len(args) < 3 {
		return fmt.Errorf("usage: relsign sign-manifest <secret-key> <manifest.json> | verify-manifest <public-key> <manifest.json> <channel>")
	}
	body, err := os.ReadFile(args[2])
	if err != nil {
		return err
	}
	if args[0] == "sign-manifest" {
		k, err := readKey(args[1])
		if err != nil {
			return err
		}
		return os.WriteFile(args[2]+".sig", release.SignChannel(k, body), 0o644)
	}
	if len(args) < 4 {
		return fmt.Errorf("usage: relsign verify-manifest <public-key> <manifest.json> <channel>")
	}
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(args[1]))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("public key invalid")
	}
	sig, err := os.ReadFile(args[2] + ".sig")
	if err != nil {
		return err
	}
	c, err := release.VerifyChannel(body, sig, pub, args[3])
	if err != nil {
		return err
	}
	fmt.Println(c.Channel, c.Version)
	return nil
}

// newer <a> <b>: Fehler, wenn a nicht neuer als b ist (der Beta-Kanal geht nur vorwärts, tools/make-channel.sh).
func newer(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: relsign newer <a> <b>")
	}
	c, err := release.Compare(args[0], args[1])
	if err != nil {
		return err
	}
	if c <= 0 {
		return fmt.Errorf("%s is not newer than %s", args[0], args[1])
	}
	return nil
}
