package main

// Schalter in Home Assistant für die Musikdienste (SERVICE_<GRUPPE>) und für SSH: Mit Home Assistant ist die
// Weboberfläche aus, ohne sie gäbe es sonst keinen Weg, sie zu schalten. Bluetooth hat seinen eigenen (bluetooth.go).

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"afterparty/esphomeapi"
)

var serviceSwitches = []struct{ group, name, icon string }{
	{"spotify", "Spotify Connect", "mdi:spotify"},
	{"airplay", "AirPlay", "mdi:cast-audio"},
	{"upnp", "DLNA", "mdi:dlna"},
	{"cast", "Google Cast", "mdi:cast"},
	{"sendspin", "Sendspin", "mdi:music-circle-outline"},
	{"tidal", "Tidal Connect", "mdi:music-note"},
	{"snapcast", "Snapcast", "mdi:speaker-multiple"},
}

// installed: alle Programme aus "# requires:" vorhanden (wie svc_ready im Hook; "a|b": eines davon genügt)?
func (d serviceDef) installed() bool {
	for _, p := range strings.Fields(strings.ReplaceAll(d.Needs, ",", " ")) {
		found := false
		for _, a := range strings.Split(p, "|") {
			_, own := exec.LookPath(filepath.Join(dataDir, "bin", a))
			_, sys := exec.LookPath(a)
			found = found || own == nil || sys == nil
		}
		if !found {
			return false
		}
	}
	return true
}

// installedGroups: Dienstgruppen, von denen mindestens ein Dienst laufen kann, mit ihrem Schalterzustand.
func installedGroups(cfg *shellConfig) map[string]bool {
	out := map[string]bool{}
	for _, d := range serviceDefs() {
		if d.installed() {
			out[d.Group] = groupEnabled(cfg, d)
		}
	}
	return out
}

func configSwitch(id, name, icon string, on func() bool) espEntity {
	key := esphomeKey(id)
	return espEntity{info: &esphomeapi.ListEntitiesSwitchResponse{ObjectID: id, Key: key, Name: name, Icon: icon,
		EntityCategory: esphomeapi.CategoryConfig},
		state: func() esphomeapi.Message { return &esphomeapi.SwitchStateResponse{Key: key, State: on()} }}
}

func (s *esphomeSvc) serviceEntities() []espEntity {
	groups := installedGroups(s.a.cfg) // einmal je Meldung: entities() entsteht jedes Mal neu
	var out []espEntity
	for _, sw := range serviceSwitches {
		if _, ok := groups[sw.group]; ok {
			out = append(out, configSwitch("service_"+sw.group, sw.name, sw.icon, func() bool { return groups[sw.group] }))
		}
	}
	return append(out, configSwitch("ssh", "SSH", "mdi:console", s.a.sshOn))
}

// serviceCommand: Schalter eines Musikdienstes oder SSH? Dann schalten.
func (s *esphomeSvc) serviceCommand(m *esphomeapi.SwitchCommandRequest) {
	if m.Key == esphomeKey("ssh") {
		logErr("ESPHome: SSH", s.a.setSSH(m.State))
		return
	}
	groups := installedGroups(s.a.cfg)
	for _, sw := range serviceSwitches {
		if _, ok := groups[sw.group]; ok && m.Key == esphomeKey("service_"+sw.group) {
			logErr("ESPHome: "+sw.name, s.a.setServiceGroup(sw.group, m.State))
		}
	}
}

func (a *app) sshOn() bool { return a.cfg.Get("SSH", "") != "off" }

// setSSH: der Hook startet oder beendet dropbear und öffnet oder schließt Port 22. Wieder an geht es hier
// oder auf der Weboberfläche, nie von selbst.
func (a *app) setSSH(on bool) error {
	v := map[bool]string{true: "on", false: "off"}[on]
	if err := a.cfg.Set(map[string]string{"SSH": v}); err != nil {
		return err
	}
	os.Remove(filepath.Join(dataDir, "first-install")) // von Hand gewählt: der Installer schaltet nichts mehr um
	logf("SSH %s", v)
	a.emit("settings", nil)
	a.wake()
	return nil
}
