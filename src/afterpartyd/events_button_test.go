package main

import "testing"

// Ein kurzer Druck der Reset-Taste kommt über die Sperre von Harmans Zurücksetzen als Taste "reset" an; anderes
// über diese Quelle nicht.
func TestVendorResetStubIsAButton(t *testing.T) {
	ta := newTestApp(t, "2026-01-01 12:00:00")
	ta.handleSourceEvent(sourceEvent{Source: "button", Args: []string{"mic", "long"}})
	ta.handleSourceEvent(sourceEvent{Source: "button", Args: []string{"reset", "short"}})
	if b := ta.Buttons(); len(b) != 1 || b[0].Name != "reset" || b[0].Value != "short" {
		t.Fatalf("Tasten: %+v", b)
	}
}
