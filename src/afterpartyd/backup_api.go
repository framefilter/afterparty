package main

import (
	"io"
	"net/http"
)

// backupRoutes: Sicherung und Diagnose.
func (w *webServer) backupRoutes(mux *http.ServeMux) {
	a := w.app
	post := postRoute(mux)
	mux.HandleFunc("/api/backup", func(rw http.ResponseWriter, r *http.Request) {
		sendTarGz(rw, fileName("afterparty-sicherung", a.cfg.Get("DEVICE_NAME", hw.DefaultName)), writeBackup)
	})
	mux.HandleFunc("/api/diag", func(rw http.ResponseWriter, r *http.Request) {
		sendTarGz(rw, fileName("afterparty-diagnose", a.cfg.Get("DEVICE_NAME", hw.DefaultName)), w.writeDiag)
	})
	post("/api/restore", func(r *http.Request) error {
		body := http.MaxBytesReader(nil, r.Body, 60<<20)
		if err := w.confirmByHeader(r); err != nil {
			io.Copy(io.Discard, body) // sonst reißt die Verbindung, bevor der Browser die Antwort liest
			return err
		}
		n, err := restoreBackup(body)
		if err != nil {
			return err
		}
		logf("Backup restored (%d files), services restarting", n)
		restartAllServices()
		return nil
	})
}
