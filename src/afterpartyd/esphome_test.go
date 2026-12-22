// waitFor: bis cond gilt. Die Frist begrenzt nur den Fehlerfall; gewartet wird auf den Zustand, nicht auf die Uhr
// (auf einem ausgelasteten Rechner dauert ein Schritt länger).
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
