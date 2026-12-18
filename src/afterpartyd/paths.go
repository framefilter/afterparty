package main

import (
	"os"
	"path/filepath"
)

// Verzeichnisse: Daten (Programme, Einstellungen, Protokolle) unter AFTERPARTY_DIR, Laufzeitdateien (PIDs, Zustände,
// Sockets) unter AFTERPARTY_RUN. Der Hook setzt beide für alle Dienste; Standard ist die Anordnung auf dem Invoke.
// Auf einem anderen Linux z. B. /opt/afterparty und /run/afterparty (targets/generic).

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

var (
	dataDir     = envOr("AFTERPARTY_DIR", "/data/afterparty")
	runDir      = envOr("AFTERPARTY_RUN", "/run")
	servicesDir = filepath.Join(dataDir, "services")
	logDir      = filepath.Join(dataDir, "log")
	hookLog     = filepath.Join(dataDir, "hook.log")
	eventsSock  = filepath.Join(runDir, "afterparty-events.sock")
	busSock     = filepath.Join(runDir, "afterparty-bus.sock")
	portsFile   = filepath.Join(dataDir, "ports.afterpartyd")
	btStateFile = filepath.Join(runDir, "afterparty-bt-state.json")
)
