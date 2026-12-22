package main

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"afterparty/esphomeapi"
	"relsign/release"
)

// Updates in Home Assistant wie bei TECHO5 (update_auto.go): Update-Entität "firmware" (Versionen, Text, Install),
// Kanal, Prüfen, automatisch installieren (Vorgabe aus) und der Status des letzten Ergebnisses.

func (s *esphomeSvc) updateEntities() []espEntity {
	cat := uint32(esphomeapi.CategoryConfig)
	return []espEntity{
		{info: &esphomeapi.ListEntitiesUpdateResponse{ObjectID: "firmware", Key: esphomeKey("firmware"), Name: "Firmware",
			DeviceClass: "firmware", EntityCategory: cat}, state: s.firmwareState},
		{info: &esphomeapi.ListEntitiesSelectResponse{ObjectID: "update_channel", Key: esphomeKey("update_channel"),
			Name: "Update channel", Icon: "mdi:source-branch", Options: release.Channels, EntityCategory: cat},
			state: func() esphomeapi.Message {
				return &esphomeapi.SelectStateResponse{Key: esphomeKey("update_channel"), State: s.a.channel()}
			}},
		{info: &esphomeapi.ListEntitiesButtonResponse{ObjectID: "check_for_updates", Key: esphomeKey("check_for_updates"),
			Name: "Check for updates", Icon: "mdi:update", EntityCategory: cat}},
		{info: &esphomeapi.ListEntitiesSwitchResponse{ObjectID: "install_updates_automatically",
			Key: esphomeKey("install_updates_automatically"), Name: "Install updates automatically", Icon: "mdi:update",
			EntityCategory: cat}, state: func() esphomeapi.Message {
			return &esphomeapi.SwitchStateResponse{Key: esphomeKey("install_updates_automatically"), State: s.a.st.Snapshot().Update.Auto}
		}},
		{info: &esphomeapi.ListEntitiesTextSensorResponse{ObjectID: "update_status", Key: esphomeKey("update_status"),
			Name: "Update status", Icon: "mdi:information-outline", EntityCategory: esphomeapi.CategoryDiagnostic},
			state: func() esphomeapi.Message {
				st := s.updateStatusText()
				return &esphomeapi.TextSensorStateResponse{Key: esphomeKey("update_status"), State: st, MissingState: st == ""}
			}},
	}
}

// firmwareState: ohne neuere Version meldet "latest" die laufende (Home Assistant zeigt dann kein Update an).
// Versionen in der Form von haVersion; die volle Kennung steht im Titel (installiert) und vorn in der Zusammenfassung
// (angeboten).
func (s *esphomeSvc) firmwareState() esphomeapi.Message {
	var offer updateInfo
	if s.a.updates != nil {
		offer = s.a.updates.Offer()
	}
	cur := currentVersion()
	st := &esphomeapi.UpdateStateResponse{Key: esphomeKey("firmware"), CurrentVersion: haVersion(cur),
		LatestVersion: haVersion(cur), Title: "Afterparty " + cur + " (" + s.a.channel() + " channel)",
		InProgress: s.a.updateStatus().Busy}
	if offer.Available {
		st.LatestVersion, st.ReleaseURL = haVersion(offer.Latest), offer.ReleaseURL
		st.ReleaseSummary = capBytes(strings.TrimSpace(offer.Latest+"\n\n"+offer.Notes), haNotesMax)
	}
	return st
}

// updateStatusText: Ergebnis der letzten Prüfung oder Meldung vom Start; ohne beides bei abgeschalteter Prüfung
// (UPDATE_CHECK) das, mit der laufenden Fassung; sonst zeigte Home Assistant nach jedem Neustart "unbekannt". Die
// Weboberfläche zeigt die abgeschaltete Prüfung eigens und den Status ungekürzt.
func (s *esphomeSvc) updateStatusText() string {
	st := ""
	if s.a.updates != nil {
		st = s.a.updates.Status()
	}
	if st == "" && updateCheckOff(s.a.cfg) {
		st = "release check off (" + currentVersion() + ")"
	}
	// Home Assistant nimmt höchstens 255 Zeichen als Zustand eines Sensors
	if r := []rune(st); len(r) > 255 {
		st = string(r[:254]) + "…"
	}
	return st
}

// haNotesMax: die ESPHome-Integration zeigt die Zusammenfassung als Release-Notes (async_release_notes, ohne Grenze);
// eine Nachricht hat aber höchstens 64 KiB, und ein langer Text der Release-API (bis 125000 Zeichen) beendete die
// Verbindung. Darum höchstens 48 KiB, an einer Zeichengrenze.
const haNotesMax = 48 << 10

func capBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// describeRe: git describe nach einem Release-Tag (vX.Y.Z-N-gHASH).
var describeRe = regexp.MustCompile(`^(v?[0-9]+\.[0-9]+\.[0-9]+)-([0-9]+)-g[0-9a-f]+$`)

// haVersion: Version für Home Assistant. Es vergleicht mit AwesomeVersion, das "v1.0.4-154-ga893433" als Vorabversion
// liest und so keine zwei Testfassungen ordnet (Updates würden nie angeboten). vX.Y.Z.N ordnet es in jeder Version
// richtig (auch ohne das Abschneiden ab "_" der ESPHome-Integration, das ältere fehlt). vX.Y.Z und alles andere
// (-dirty, dev) bleibt.
func haVersion(v string) string {
	if m := describeRe.FindStringSubmatch(v); m != nil {
		return m[1] + "." + m[2]
	}
	return v
}

// updateControl: Befehle an die Update-Entitäten; true = erledigt.
func (s *esphomeSvc) updateControl(m esphomeapi.Message) bool {
	switch m := m.(type) {
	case *esphomeapi.UpdateCommandRequest:
		if m.Key != esphomeKey("firmware") {
			return false
		}
		switch m.Command {
		case esphomeapi.UpdateCommandInstall:
			logErr("ESPHome: update", s.a.startUpdate())
			s.a.emit("update", nil)
		case esphomeapi.UpdateCommandCheck:
			s.checkNow()
		}
	case *esphomeapi.SelectCommandRequest:
		if m.Key != esphomeKey("update_channel") {
			return false
		}
		logErr("ESPHome: update channel", s.a.setUpdateSetting(func(u *UpdateSettings) { u.Channel = m.State }))
	case *esphomeapi.SwitchCommandRequest:
		if m.Key != esphomeKey("install_updates_automatically") {
			return false
		}
		logErr("ESPHome: automatic updates", s.a.setUpdateSetting(func(u *UpdateSettings) { u.Auto = m.State }))
	case *esphomeapi.ButtonCommandRequest:
		if m.Key != esphomeKey("check_for_updates") {
			return false
		}
		s.checkNow()
	default:
		return false
	}
	return true
}

func (s *esphomeSvc) checkNow() {
	if s.a.updates != nil {
		go s.a.updates.Check()
	}
}

// setUpdateSetting ändert die Update-Einstellungen geprüft (wie PUT /api/settings/update) und meldet sie.
func (a *app) setUpdateSetting(f func(*UpdateSettings)) error {
	v := a.st.Snapshot().Update
	f(&v)
	if err := v.check(); err != nil {
		return err
	}
	if err := a.st.Update(func(s *Settings) { s.Update = v }); err != nil {
		return err
	}
	a.emit("settings", nil)
	return nil
}
