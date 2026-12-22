package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
)

// Ports für den Hook: zusätzliche Ports, die afterpartyd braucht (Wyoming-Satellit oder ESPHome-API), für die
// Firewall des Hooks (/data/afterparty/ports.afterpartyd, gleiches Format wie ports.local).

var portsMu sync.Mutex

func (a *app) writePorts() {
	portsMu.Lock()
	defer portsMu.Unlock()
	var lines []string
	if a.voice != nil {
		if port := a.voice.listenPort(); port > 0 {
			lines = append(lines, fmt.Sprintf("tcp %d sprachassistent", port))
		}
	}
	if a.esphome != nil && a.esphome.running() {
		lines = append(lines, fmt.Sprintf("tcp %d esphome", esphomePort))
	}
	body := "# von afterpartyd geschrieben (Sprachassistent, ESPHome-API), nicht von Hand ändern\n" + strings.Join(lines, "\n")
	if len(lines) > 0 {
		body += "\n"
	}
	if b, err := os.ReadFile(portsFile); err == nil && string(b) == body {
		return
	}
	tmp := portsFile + ".new"
	if os.WriteFile(tmp, []byte(body), 0o644) == nil {
		os.Rename(tmp, portsFile)
	}
}
