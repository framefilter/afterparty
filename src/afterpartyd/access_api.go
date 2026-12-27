package main

import (
	"net/http"
)

// accessRoutes: Zugang: API-Schlüssel und SSH-Schlüssel.
func (w *webServer) accessRoutes(mux *http.ServeMux) {
	post := postRoute(mux)
	mux.HandleFunc("/api/tokens", func(rw http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(rw, w.tokens.List())
		case http.MethodPost:
			var v struct{ Name, Scope string }
			if err := decode(r, &v); err != nil {
				fail(rw, 400, err)
				return
			}
			tok, t, err := w.tokens.Create(v.Name, v.Scope)
			if err != nil {
				fail(rw, 400, err)
				return
			}
			logf("API key %q (%s) created", t.Name, t.Scope)
			writeJSON(rw, map[string]any{"token": tok, "info": t})
		default:
			http.Error(rw, "GET or POST required", http.StatusMethodNotAllowed)
		}
	})
	post("/api/tokens/delete", func(r *http.Request) error {
		var v struct{ ID string }
		if err := decode(r, &v); err != nil {
			return err
		}
		return w.tokens.Delete(v.ID)
	})
	w.sshRoutes(mux)
}

func (w *webServer) sshRoutes(mux *http.ServeMux) {
	post := postRoute(mux)
	mux.HandleFunc("/api/ssh-keys", func(rw http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			k, err := listSSHKeys()
			if err != nil {
				fail(rw, 500, err)
				return
			}
			writeJSON(rw, k)
		case http.MethodPost:
			var v struct{ Key, Password string }
			err := decode(r, &v)
			if err == nil {
				err = w.confirm(r, v.Password)
			}
			if err != nil {
				fail(rw, 400, err)
				return
			}
			k, err := addSSHKey(v.Key)
			if err != nil {
				fail(rw, 400, err)
				return
			}
			logf("SSH key %s (%s) added", k.Fingerprint, k.Comment)
			w.app.wake()
			writeJSON(rw, k)
		default:
			http.Error(rw, "GET or POST required", http.StatusMethodNotAllowed)
		}
	})
	// das aktuelle Passwort prüfen, bevor die Einrichtung weitergeht
	post("/api/confirm", func(r *http.Request) error {
		var v struct{ Password string }
		if err := decode(r, &v); err != nil {
			return err
		}
		return w.confirm(r, v.Password)
	})
	post("/api/ssh", func(r *http.Request) error {
		var v struct {
			On       bool
			Password string
		}
		if err := decode(r, &v); err != nil {
			return err
		}
		if v.On { // aus geht ohne
			if err := w.confirm(r, v.Password); err != nil {
				return err
			}
		}
		return w.app.setSSH(v.On)
	})
	post("/api/ssh-keys/delete", func(r *http.Request) error {
		var v struct{ Fingerprint string }
		if err := decode(r, &v); err != nil {
			return err
		}
		if err := deleteSSHKey(v.Fingerprint); err != nil {
			return err
		}
		logf("SSH key %s removed", v.Fingerprint)
		w.app.wake()
		return nil
	})
}
