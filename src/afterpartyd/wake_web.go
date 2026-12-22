package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// wakeListing: Aktivierungswörter für die Weboberfläche (GET /api/voice/wake-words).
type wakeListing struct {
	Models    []wakeModel `json:"models"`
	Offered   []string    `json:"offered"` // wählbar (eindeutige Wortformen)
	Slots     []string    `json:"slots"`
	Active    []string    `json:"active"`
	Off       bool        `json:"off"`
	Problem   string      `json:"problem,omitempty"`
	ProblemDe string      `json:"problemDe,omitempty"`
	Count     int         `json:"count"`
	MaxCount  int         `json:"maxCount"`
	Bytes     int         `json:"bytes"`
	MaxBytes  int         `json:"maxBytes"`
}

func (a *app) wakeList() wakeListing {
	set := a.st.Voice()
	l := wakeListing{Models: wakeCatalog(set.HiddenWakeWords, a.version), Slots: wakeSlots(set),
		Active: a.activeWakeWords(set), Off: set.WakeOff, MaxCount: wakeMaxModels, MaxBytes: wakeMaxTotal}
	l.Problem, l.ProblemDe = a.wakeProblem(set)
	l.Offered = []string{}
	for _, m := range wakeOffered(wakeModels(set.HiddenWakeWords, a.version)) {
		l.Offered = append(l.Offered, m.Name)
	}
	for _, s := range wakeSources {
		files, _ := filepath.Glob(filepath.Join(wakeCustomDir, s.dir, "*"))
		for _, f := range files {
			if fi, err := os.Stat(f); err == nil && fi.Mode().IsRegular() {
				l.Bytes += int(fi.Size())
				if filepath.Ext(f) == ".tflite" {
					l.Count++
				}
			}
		}
	}
	if l.Models == nil {
		l.Models = []wakeModel{}
	}
	return l
}

// wakeRoutes: eigene Aktivierungswörter (nur mit angemeldeter Sitzung, tokens.go).
//
//	POST   /api/voice/wake-words/upload        Modell (.tflite) mit Beschreibung (.json) oder Wortform, Schwelle, Fenster
//	POST   /api/voice/wake-words/fetch         {"url": "…/name.json", "sha256": "…"}
//	DELETE /api/voice/wake-words/<name>        eigenes Modell löschen
//	PUT    /api/voice/wake-words/<name>/hidden {"hidden": true} (eingebaute)
//	POST   /api/voice/wake-words/<name>/check  erneut prüfen
//	POST   /api/voice/wake-words/<name>/test   20 s Probe
func (w *webServer) wakeRoutes(mux *http.ServeMux) {
	a := w.app
	mux.HandleFunc("/api/voice/wake-words/", func(rw http.ResponseWriter, r *http.Request) {
		m, err := a.wakeRequest(r)
		if err != nil {
			fail(rw, 400, err)
			return
		}
		writeJSON(rw, map[string]any{"ok": true, "model": m})
	})
}

func (a *app) wakeRequest(r *http.Request) (any, error) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/voice/wake-words/")
	name, verb, _ := strings.Cut(rest, "/")
	switch {
	case r.Method == http.MethodPost && rest == "upload":
		r.Body = http.MaxBytesReader(nil, r.Body, wakeMaxModel+wakeJSONMax+64<<10)
		return a.uploadWake(r)
	case r.Method == http.MethodPost && rest == "fetch":
		var req struct{ URL, SHA256 string }
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return a.importWakeLink(strings.TrimSpace(req.URL), req.SHA256)
	case wakeName.MatchString(name):
		return a.wakeItemRequest(r, name, verb)
	}
	return nil, uiErrorf("unknown request", "unbekannte Anfrage")
}

// wakeItemRequest: Anfragen zu einem Modell.
func (a *app) wakeItemRequest(r *http.Request, name, verb string) (any, error) {
	switch {
	case r.Method == http.MethodDelete && verb == "":
		return nil, a.deleteWake(name)
	case r.Method == http.MethodPut && verb == "hidden":
		var req struct{ Hidden bool }
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return nil, a.setWakeHidden(name, req.Hidden)
	case r.Method == http.MethodPost && verb == "check":
		return nil, a.recheckWake(name)
	case r.Method == http.MethodPost && verb == "test":
		if a.voice == nil {
			return nil, uiErrorf("voice assistant not set up", "Sprachassistent nicht eingerichtet")
		}
		return nil, a.voice.StartWakeTest(name)
	}
	return nil, uiErrorf("unknown request", "unbekannte Anfrage")
}

// uploadWake: Formular mit "model" (.tflite) und "manifest" (.json) oder den Feldern phrase, cutoff, window.
func (a *app) uploadWake(r *http.Request) (wakeModel, error) {
	if err := r.ParseMultipartForm(wakeMaxModel + wakeJSONMax + 64<<10); err != nil {
		return wakeModel{}, uiErrorf("upload too large or broken", "Hochladen zu groß oder fehlerhaft")
	}
	defer r.MultipartForm.RemoveAll()
	model, mname, err := formFile(r, "model", wakeMaxModel)
	if err != nil || model == nil {
		return wakeModel{}, uiErrorf("model file (.tflite) missing or larger than 512 KB", "Modelldatei (.tflite) fehlt oder ist größer als 512 KB")
	}
	manifest, _, err := formFile(r, "manifest", wakeJSONMax)
	if err != nil {
		return wakeModel{}, uiErrorf("description larger than 8 KB", "Beschreibung größer als 8 KB")
	}
	if manifest == nil {
		cutoff, _ := strconv.ParseFloat(r.FormValue("cutoff"), 64)
		window, _ := strconv.Atoi(r.FormValue("window"))
		manifest, _ = json.Marshal(map[string]any{"type": "micro", "version": 2, "wake_word": strings.TrimSpace(r.FormValue("phrase")),
			"micro": map[string]any{"probability_cutoff": cutoff, "sliding_window_size": window, "feature_step_size": 10}})
	}
	var j struct {
		WakeWord string `json:"wake_word"`
	}
	json.Unmarshal(manifest, &j)
	id := wakeID(j.WakeWord)
	if j.WakeWord == "" {
		id = wakeID(strings.TrimSuffix(mname, ".tflite"))
	}
	return a.installWake("user", id, manifest, model)
}

func formFile(r *http.Request, field string, max int) ([]byte, string, error) {
	f, h, err := r.FormFile(field)
	if err != nil {
		return nil, "", nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(max)+1))
	if err == nil && len(b) > max {
		err = uiErrorf("file too large", "Datei zu groß")
	}
	return b, h.Filename, err
}
