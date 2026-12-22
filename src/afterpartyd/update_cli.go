package main

// updateFromFile: Update aus einer Paketdatei (Signatur daneben als <paket>.sig), mit denselben Prüfungen wie über die
// Weboberfläche (Schlüssel UPDATE_PUBKEY, Zielgerät, neuere Version, Platz auf /data), dann apply-update.sh. Für
// Updates über SSH: afterpartyd -update-file /tmp/afterparty-v1.2.3-invoke.tar.gz
func updateFromFile(cfgPath, pkg string) error { return updateFromFileMode(cfgPath, pkg, false) }

// updateFromFileMode: withoutRollback = -without-rollback (installiert auch ohne Platz für die Rücknahme-Kopie).
func updateFromFileMode(cfgPath, pkg string, withoutRollback bool) error {
	cfg := &shellConfig{path: cfgPath}
	selectTarget(envOr("AFTERPARTY_TARGET", cfg.Get("TARGET", defaultTarget)))
	key := cfg.Get("UPDATE_PUBKEY", "")
	if key == "" {
		return uiErrorf("no UPDATE_PUBKEY set: this speaker accepts no signed packages",
			"kein UPDATE_PUBKEY gesetzt: dieser Lautsprecher nimmt keine signierten Pakete an")
	}
	src, err := openRegular(pkg)
	if err != nil {
		return err
	}
	defer src.Close()
	sig, err := readSig(pkg + ".sig")
	if err != nil {
		return err
	}
	if _, err := checkSignature(sig, key, currentVersion(), hw.Package); err != nil {
		return err
	}
	return (&app{cfg: cfg}).installPackageMode(src, sig, key, withoutRollback)
}
