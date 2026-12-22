package main

import (
	"slices"
	"testing"
)

// Themen der Namen vor den Umbenennungen: Home Assistant soll keine verwaisten Entitäten behalten.
func TestMQTTLegacyTopics(t *testing.T) {
	old := "leucht" + "feuer"
	got := legacyDiscoveryTopics("homeassistant", "sensor", "abc", "volume")
	for _, want := range []string{"homeassistant/sensor/invoke_abc/volume/config", "homeassistant/sensor/" + old + "_abc/volume/config"} {
		if !slices.Contains(got, want) {
			t.Errorf("fehlt %s in %v", want, got)
		}
	}
	st := legacyStatusTopics("abc")
	if !slices.Contains(st, "invoke/abc/status") || !slices.Contains(st, old+"/abc/status") {
		t.Errorf("Verfügbarkeit: %v", st)
	}
}
