package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"
	_ "time/tzdata" // alle Zeitzonen, die die Oberfläche anbietet, auch ohne /usr/share/zoneinfo
)

var version = "dev"

// longCalls: calls of their own that need the settings and run for as long as it takes; the result is the exit code.
var longCalls = map[string]func() int{"-ble-setup": improvCommand, "-find-sendspin": findSendspinCommand}

// helperCall: Aufrufe, die keinen Dienst starten. Aus librespot (--onevent) und shairport-sync: Ereignis weitergeben
// und sofort enden (events.go). -wake-check: Prüfung eines fremden Modells für das Aktivierungswort im eigenen Prozess
// (wake_check.go). -erase-dry-run, -erase-now, -erase-resume: "Alle Einstellungen löschen" (erase_run.go).
// -ble-setup: WLAN-Einrichtung über Bluetooth (improv.go).
func helperCall(args []string) bool {
	switch {
	case len(args) == 2 && (args[1] == "-erase-dry-run" || args[1] == "-erase-now" || args[1] == "-erase-resume"):
		os.Exit(eraseCommand(args[1], os.Stdout))
	case len(args) >= 3 && args[1] == "-source-event":
		sendSourceEvent(args[2], args[3:])
		return true
	case len(args) == 4 && args[1] == "-wake-check":
		os.Exit(wakeCheckChild(args[2], args[3]))
	case len(args) >= 2 && asUser[args[1]] != nil:
		os.Exit(asUserCall(args))
	case len(args) >= 2 && waitStart[args[1]] != nil:
		configureTarget(&shellConfig{path: filepath.Join(dataDir, "config")})                // welche Schnittstelle das WLAN ist
		err := startNamed(args, deviceMAC(), 2*time.Second, announceIPs, waitStart[args[1]]) // kehrt nur bei einem Fehler zurück
		fmt.Fprintln(os.Stderr, "afterpartyd "+args[1]+":", err)
		os.Exit(1)
	case len(args) >= 2 && longCalls[args[1]] != nil:
		configureTarget(&shellConfig{path: filepath.Join(dataDir, "config")})
		os.Exit(longCalls[args[1]]())
	}
	return false
}

// configureTarget: Zielgerät und WLAN-Schnittstelle aus der Konfiguration.
func configureTarget(cfg *shellConfig) {
	selectTarget(envOr("AFTERPARTY_TARGET", cfg.Get("TARGET", defaultTarget)))
	if w := cfg.Get("WIFI_IFACE", ""); w != "" {
		hw.WifiIface = w
	}
}

func main() {
	if helperCall(os.Args) {
		return
	}
	cfgPath := flag.String("config", filepath.Join(dataDir, "config"), "Shell-Konfiguration")
	dataPath := flag.String("data", filepath.Join(dataDir, "afterpartyd.json"), "Einstellungen von afterpartyd")
	listen := flag.String("listen", ":80", "Adresse der Weboberfläche")
	sessPath := flag.String("sessions", filepath.Join(dataDir, "sessions.json"), "Ablage der Anmelde-Sitzungen")
	setPass := flag.Bool("set-password", false, "Passwort der Weboberfläche aus der ersten Zeile von stdin setzen (gehasht) und beenden")
	wdAlive := flag.String("watchdog", "", "Hardware-Watchdog füttern, solange diese Lebenszeichen-Datei frisch ist (vom Hook)")
	wdDev := flag.String("watchdog-dev", "/dev/watchdog", "Watchdog-Gerät")
	guardPid := flag.Int("update-guard", 0, "watch the restart of apply-update.sh (its pid): stop a step that hangs, then end with it")
	updFile := flag.String("update-file", "", "Update aus dieser Paketdatei (Signatur daneben als .sig) wie über die Weboberfläche, dann beenden")
	noRollback := flag.Bool("without-rollback", false, "mit -update-file: auch ohne Platz für die Rücknahme-Kopie installieren (dann ohne Rückfall)")
	webTLS := flag.Bool("web-tls", false, "HTTPS-Art und -Port der Weboberfläche ausgeben, wie der Dienst sie liest (\"off 443\", \"on 443\"), und beenden")
	flag.Parse()
	noNewPrivs()
	log.SetOutput(redactingWriter{os.Stderr}) // vor allem anderen: kein Pairing-Token im Protokoll (log_redact.go)
	if *webTLS {
		if err := printWebTLS(*cfgPath); err != nil {
			os.Exit(1)
		}
		return
	}
	if *guardPid > 1 {
		runUpdateGuard(*guardPid, guardTick, guardMax, guardLife)
		return
	}
	if oneShot(*cfgPath, *setPass, *updFile, *noRollback, *wdAlive, *wdDev) {
		return
	}
	if demoRequested() {
		runDemo(*listen)
		return
	}
	log.SetFlags(log.LstdFlags)
	sweepPlayers() // Wiedergabe der vorigen Laufzeit (player_orphans.go)

	cfg := &shellConfig{path: *cfgPath}
	setMediaUID(playerUID(cfg, "MEDIA_UID")) // gst-launch ohne root (media.go)
	sendspinUIDFn = func() int {
		if toBluetooth() {
			return 0
		}
		return parseUID(playerUID(cfg, "SENDSPIN_UID"))
	}
	configureTarget(cfg)
	if c := cfg.Get("ALSA_CARD", ""); c != "" {
		hw.MixerCard = c
	}
	adoptLegacySettings(*dataPath)
	st := loadStore(*dataPath)
	tokens := loadTokens(filepath.Join(dataDir, "tokens.json"))
	migrateAPIKeys(st, tokens) // vor allem, was die Einstellungen speichert
	adoptConfigTimezone(st, cfg.Get("TIMEZONE", ""))
	setProcessZone(st.Snapshot().Timezone)
	a := newApp(cfg, st)
	a.applyZone()

	hash := ensurePassword(cfg)
	// Lautstärke ("Afterparty Music": gespiegelt oder eigen) und Quellen-Regler
	a.out.ensureConf()
	a.mix = newMixSync(amixer{card: hw.MixerCard})
	a.mix.mirror = hw.MirrorCtl
	a.mix.SetTrims(st.Snapshot().Sources.Trims())
	a.Listen(a.settingsChanged)
	a.src.restore()
	go a.mix.Run()
	// Treiber des Zielgeräts (Invoke: WAMP-Router, Tasten), lokaler Bus für btagent und castrecv
	if hw.start != nil {
		hw.start(a)
	}
	go a.bus.Serve(busSock)
	go a.wifi.Run()
	go a.src.Run()
	a.snapVol = newSnapVolume(a)
	go a.serveEvents()
	go a.readAirplayMeta()
	a.startWatchers()
	a.eq = newEqWriter(a, eqPath)
	go a.eq.Run()
	if hw.ring != nil { // Erweiterung Leuchtring: Visualizer und Szenen
		a.viz = newVisualizer(a, micRing{w: hw.ring.writer(), a: a})
		a.viz.scenes = []ringScene{a.setupScene, a.voiceScene, a.sunriseScene, a.timerScene, a.micScene}
		a.led = holdLED{ledAPI: a.led, v: a.viz}
		go a.viz.Run()
	}
	// vor dem ersten Takt: Timer und Wecker aus der Zeit vor dem Neustart
	a.sch.restartTimers()
	sleeping := a.sch.vol.load()
	a.sch.restoreAlarms()
	go a.sch.finishVolume(sleeping)
	go a.sch.Run()
	a.logs = newLogHub(a)
	a.logs.skipOld()
	go a.logs.Run()
	go newKernLog().Run()
	a.brief = newBriefing(a)
	go a.brief.Run()
	a.peers = newPeerHub(a)
	go a.peers.Browse()
	w := &webServer{app: a, login: newLoginState(hash), tokens: tokens}
	a.page = newWebPage(a, w, *listen)
	startVoice(a)
	w.login.load(*sessPath)
	go w.login.janitor()
	go func() {
		for range time.Tick(10 * time.Minute) {
			w.tokens.flush()
		}
	}()
	if err := a.page.Start(); err != nil {
		log.Fatal(err)
	}
	select {}
}

// webUIOff: WEB_UI="off" - afterpartyd ohne Weboberfläche: kein Port, keine Ankündigung, kein HTTPS; die Firewall
// lässt ihre Ports zu (hook.sh). Alles andere (Wecker, Timer, ESPHome, Sprachassistent, Dienste) läuft weiter.
func webUIOff(cfg *shellConfig) bool { return cfg.Get("WEB_UI", "") == "off" }

// announcePort: Port der Weboberfläche für die Geräte-Übersicht (mDNS), 0 = keiner
func announcePort(cfg *shellConfig, listen string, tlsOn bool) int {
	if webUIOff(cfg) {
		return 0
	}
	_, port, _ := net.SplitHostPort(listen)
	p, _ := strconv.Atoi(port)
	if tlsOn {
		p, _ = strconv.Atoi(cfg.Get("WEB_TLS_PORT", "443"))
	}
	return p
}

// startVoice: Sprachassistent und ESPHome-API; Apply startet die API nach den Einstellungen.
func startVoice(a *app) {
	sweepWakeCrashes() // vor dem ersten Laden eines eigenen Aktivierungsworts
	a.voice = newVoice(a)
	a.watchVendorMic()
	a.esphome = newESPHome(a)
	a.esphome.zc = a.peers.ESPHomeZeroconf
	a.voice.Apply()
	go a.voice.Run()
	go newSsVolume(a).Run()
	go newDlnaVolume(a).Run()
	go a.snapVol.Run()
	a.startWakeRecheck()
}

// oneShot: Aufrufe, die nur eine Aufgabe erledigen und enden (Watchdog, Passwort, Update aus einer Datei).
func oneShot(cfgPath string, setPass bool, updFile string, noRollback bool, wdAlive, wdDev string) bool {
	var err error
	switch {
	case wdAlive != "":
		runWatchdog(wdAlive, wdDev)
		return true
	case updFile != "":
		err = updateFromFileMode(cfgPath, updFile, noRollback)
	case setPass:
		err = setPasswordFromStdin(cfgPath)
	default:
		return false
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, cliText(err))
		os.Exit(1)
	}
	return true
}
