package main

import (
	"encoding/json"
	"os"
)

// btagent schreibt seinen Zustand nach /run/afterparty-bt-state.json (Pairing-Fenster offen oder nicht) und nimmt
// Befehle über das WAMP-Thema "afterparty.bt.pairing" entgegen ("toggle" | "open" | "close").

type btState struct {
	Open   bool  `json:"open"`
	Until  int64 `json:"until"`  // Ende des offenen Fensters (Unix-Zeit), 0 = zu oder immer offen
	Window int64 `json:"window"` // Länge des Fensters in Sekunden (btagent -pairing-window), 0 = unbekannt
}

func readBT() btState {
	var s btState
	if b, err := os.ReadFile(btStateFile); err == nil {
		json.Unmarshal(b, &s)
	}
	return s
}

func btPairingOpen() bool { return readBT().Open }
