	// /run des Rechners ist nicht beschreibbar (Sperre der Updates): ein eigenes für die Tests
	d, err := os.MkdirTemp("", "lf-run-")
	if err != nil {
		panic(err)
	}
	runDir = d
	code := m.Run()
	os.RemoveAll(d)
	os.Exit(code)
