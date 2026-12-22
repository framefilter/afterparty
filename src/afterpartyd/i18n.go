package main

import (
	"errors"
	"fmt"
	"log"
	"strings"
)

// Meldungen an die Oberfläche in zwei Sprachen. Error() bleibt deutsch (Tests wie bisher; das Protokoll nimmt über logf
// die englische Fassung); die API schickt zusätzlich die englische Fassung ("errorEn" neben "error", bei Statusfeldern
// "…En"), die Oberfläche wählt nach ihrer Sprache. Fehler ohne Übersetzung erscheinen in beiden Sprachen im Original.
type uiError struct {
	en, de string
	err    error // mit %w eingepackter Fehler
}

func (e *uiError) Error() string { return e.de }
func (e *uiError) Unwrap() error { return e.err }

// uiErrorf formatiert beide Fassungen mit denselben Werten; eingesetzte Fehler erscheinen in der englischen Fassung
// englisch.
func uiErrorf(en, de string, args ...any) error {
	d := fmt.Errorf(de, args...)
	return &uiError{en: fmt.Errorf(en, englishArgs(args)...).Error(), de: d.Error(), err: errors.Unwrap(d)}
}

// englishErr setzt einen Fehler mit %v oder %w in seiner englischen Fassung ein.
type englishErr struct{ err error }

func (e englishErr) Error() string { return english(e.err) }

// logf schreibt ins Protokoll; das Protokoll ist englisch, eingesetzte Fehler erscheinen darum in ihrer englischen
// Fassung.
func logf(format string, args ...any) { log.Printf(format, englishArgs(args)...) }

// englishArgs ersetzt Fehler in den Werten durch ihre englische Fassung.
func englishArgs(args []any) []any {
	out := make([]any, len(args))
	for i, a := range args {
		if err, ok := a.(error); ok && err != nil {
			out[i] = englishErr{err}
		} else {
			out[i] = a
		}
	}
	return out
}

// english liefert die englische Fassung einer Meldung (sonst den Originaltext).
func english(err error) string {
	if err == nil {
		return ""
	}
	var u *uiError
	if errors.As(err, &u) {
		if u == err {
			return u.en
		}
		// fremde Hülle (fmt.Errorf, url.Error): den übersetzten Teil im Text austauschen
		return strings.Replace(err.Error(), u.de, u.en, 1)
	}
	return err.Error()
}

// uiText: Meldung, deren Fassungen schon fertig vorliegen (z. B. die Antwort eines anderen Geräts).
func uiText(en, de string) error {
	if en == "" {
		en = de
	}
	return &uiError{en: en, de: de}
}

// cliText: Meldung für die Kommandozeile in beiden Sprachen.
func cliText(err error) string {
	if en := english(err); en != err.Error() {
		return err.Error() + " / " + en
	}
	return err.Error()
}
