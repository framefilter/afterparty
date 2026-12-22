package main

import (
	"reflect"
	"strings"
	"testing"

	"afterparty/esphomeapi"
)

func findEntity(s *esphomeSvc, id string) *espEntity {
	for _, e := range s.entities() {
		if reflect.ValueOf(e.info).Elem().FieldByName("ObjectID").String() == id {
			return &e
		}
	}
	return nil
}

// Update-Entitäten: Firmware zeigt die angebotene Version mit Text, Kanal und Automatik lassen sich schalten (geprüft
// wie in der Weboberfläche), der Status zeigt das letzte Ergebnis.
func TestESPHomeUpdateEntities(t *testing.T) {
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
	ta, s := esphomeSetup(t, "")
	u := newUpdater(ta.app)
	u.status = "installed v1.0.4"
	u.offer = updateInfo{Available: true, Latest: "v9.9.9", Notes: "## Neu", ReleaseURL: "https://example.com/r"}
	ta.app.updates = u
	for _, id := range []string{"firmware", "update_channel", "check_for_updates", "install_updates_automatically", "update_status"} {
		if findEntity(s, id) == nil {
			t.Fatalf("Entität %s fehlt", id)
		}
	}
	fw := findEntity(s, "firmware").state().(*esphomeapi.UpdateStateResponse)
	if fw.LatestVersion != "v9.9.9" || fw.ReleaseSummary != "v9.9.9\n\n## Neu" || !strings.HasSuffix(fw.Title, " (stable channel)") {
		t.Fatalf("%+v", fw)
	}
	if st := findEntity(s, "update_status").state().(*esphomeapi.TextSensorStateResponse); st.State != "installed v1.0.4" {
		t.Fatalf("Status %q", st.State)
	}
	s.command(&esphomeapi.SelectCommandRequest{Key: esphomeKey("update_channel"), State: "beta"})
	s.command(&esphomeapi.SwitchCommandRequest{Key: esphomeKey("install_updates_automatically"), State: true})
	if set := ta.st.Snapshot().Update; set.Channel != "beta" || !set.Auto {
		t.Fatalf("%+v", set)
	}
	s.command(&esphomeapi.SelectCommandRequest{Key: esphomeKey("update_channel"), State: "nightly"})
	if ta.st.Snapshot().Update.Channel != "beta" {
		t.Fatal("unbekannter Kanal übernommen")
	}
	// ohne angebotene Version: latest = laufende Version (kein Update in Home Assistant)
	u.offer = updateInfo{}
	if fw := findEntity(s, "firmware").state().(*esphomeapi.UpdateStateResponse); fw.LatestVersion != fw.CurrentVersion {
		t.Fatalf("%+v", fw)
	}
}
