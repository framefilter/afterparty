// relsign: Schlüssel erzeugen, Release-Pakete signieren und prüfen (Ed25519).
// Signiert werden Version, Zielgerät und SHA-256 des Pakets gemeinsam (Format: Paket release); das prüft afterpartyd vor
// einem Update aus der Weboberfläche (src/afterpartyd/update.go) und install.sh --prebuilt.
//
//	relsign keygen <geheimer-schlüssel>                       Schlüsselpaar erzeugen; gibt den öffentlichen Schlüssel (Base64) aus
//	relsign pub <geheimer-schlüssel>                          öffentlichen Schlüssel ausgeben
//	relsign sign <geheimer-schlüssel> <paket> <version> <ziel> schreibt <paket>.sig
//	relsign verify <öffentlich-base64> <paket> [<sig>]        prüft und gibt "<version> <ziel>" aus
//	relsign manifest -channel stable|beta -version v -base-url <adresse> [-title t] [-notes-file f] [-release-url u]
//	        [-o manifest.json] <paket>...                    Kanal-Manifest (release.ChannelManifest) aus fertigen Paketen
//	relsign sign-manifest <geheimer-schlüssel> <manifest.json> schreibt <manifest.json>.sig
//	relsign verify-manifest <öffentlich-base64> <manifest.json> <kanal>  gibt Kanal und Version aus
//	relsign newer <a> <b>                                     Rückgabe 0, wenn Version a neuer als b ist
//
// Der geheime Schlüssel (Base64 des 32-Byte-Seeds) darf nie ins Repository; in der CI kommt er aus einem Secret.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"relsign/release"
)

func digest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return release.Digest(f)
}

func readKey(path string) (ed25519.PrivateKey, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("%s is not a relsign secret key", path)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func run(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: relsign keygen|pub|sign|verify ... (see the source)")
	}
	switch args[0] {
	case "keygen":
		return keygen(args[1])
	case "pub":
		k, err := readKey(args[1])
		if err != nil {
			return err
		}
		fmt.Println(base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey)))
	case "sign":
		return sign(args)
	case "manifest":
		return buildManifest(args[1:])
	case "newer":
		return newer(args[1:])
	case "sign-manifest", "verify-manifest":
		return manifestSig(args)
	case "verify":
		return verify(args)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
	return nil
}

func keygen(path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(priv.Seed())+"\n"), 0o600); err != nil {
		return err
	}
	fmt.Println(base64.StdEncoding.EncodeToString(pub))
	return nil
}

// verify: relsign verify <öffentlich> <paket> [<sig>]
func verify(args []string) error {
	if len(args) < 3 {
		return fmt.Errorf("usage: relsign verify <public-key> <package> [<sig>]")
	}
	sigPath := args[2] + ".sig"
	if len(args) > 3 {
		sigPath = args[3]
	}
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(args[1]))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("public key invalid")
	}
	sb, err := os.ReadFile(sigPath)
	if err != nil {
		return err
	}
	m, err := release.Verify(sb, pub)
	if err != nil {
		return err
	}
	if d, err := digest(args[2]); err != nil || d != m.SHA256 {
		return fmt.Errorf("signature does NOT match the package")
	}
	fmt.Println(m.Version, m.Target)
	return nil
}

// sign: relsign sign <schlüssel> <paket> <version> <ziel>
func sign(args []string) error {
	if len(args) < 5 {
		return fmt.Errorf("usage: relsign sign <secret-key> <package> <version> <target>")
	}
	k, err := readKey(args[1])
	if err != nil {
		return err
	}
	d, err := digest(args[2])
	if err != nil {
		return err
	}
	sig, err := release.Sign(k, release.Manifest{Version: args[3], Target: args[4], SHA256: d})
	if err != nil {
		return err
	}
	return os.WriteFile(args[2]+".sig", sig, 0o644)
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "relsign:", err)
		os.Exit(1)
	}
}

func base64Pub(k ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey))
}
