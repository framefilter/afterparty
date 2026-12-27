package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// Harman Kardon Invoke: Lautstärke, Stumm, Tasten und Ring-Animationen führt die Hersteller-Software audio-ui; sie
// ist über ihren WAMP-Router (bonefish, 127.0.0.1:9999) erreichbar. Das Drehrad setzt den ALSA-Regler "system", den
// afterpartyd auf "Afterparty Music" spiegelt. Der Leuchtring hängt als MCU an /dev/i2c-0 (Adresse 0x36); einzelne
// Bilder schreibt afterpartyd direkt (0e 01 + 13 x RGB), Animationen spielt mcu-interface aus /usr/share/lights.

var invokeWAMP = struct {
	VolumeChanged, MuteChanged, InputEvent       string
	VolumeGet, VolumeAdjust, MuteSet, MuteToggle string
	LEDAnimate, LEDOff                           string
}{
	VolumeChanged: "com.harman.volumeChanged", MuteChanged: "com.harman.musicMuteChanged", InputEvent: "com.harman.test.inputEvent",
	VolumeGet: "com.harman.volumeGet", VolumeAdjust: "com.harman.volumeAdjust", MuteSet: "com.harman.musicMuteSet",
	MuteToggle: "com.harman.musicMuteToggle", LEDAnimate: "com.harman.ledAnimate", LEDOff: "com.harman.ledOff",
}

// eigene Animationsnamen -> Muster der Hersteller-Software
var invokeAnimations = map[string]string{
	"alarm": "L_111_c_alarm", "timer": "L_112_c_timer", "success": "L_106_c_success",
	// Bluetooth wie die Hersteller-Software (audio-ui): Kopplungsfenster offen = Muster der Einrichtung, wiederholt;
	// Gerät verbunden = "verbunden". bt_open: ältere btagent
	"bt_pairing": "L_302_d_wifisetup", "bt_connected": "L_402b_o_apconnected", "bt_open": "L_106_c_success",
}

// Töne der Hersteller-Software zu den Rückmeldungen (audio-ui spielt sie dort). Für den Abbruch hat audio-ui keinen
// Ton; ihr Kopplungston ist der Einstiegston der WLAN-Einrichtung (S_302, fast gleich), daher hier deren Ausstiegston.
var invokeCues = map[string]string{
	"bt_pairing":   "/usr/share/sounds/podium/S_307_d_btpairing.wav",
	"bt_connected": "/usr/share/sounds/podium/S_308_d_btconnected.wav",
	"bt_cancelled": "/usr/share/sounds/podium/S_304_d_exitwifisetup.wav",
}

// invokeErase: "Alle Einstellungen löschen" auf dem Invoke, nach dem Vorbild von Harmans eigenem Zurücksetzen
// (/usr/sbin/factory-reset): Anzeige, podium anhalten, /data leeren, dann SetFacDefault. Das löscht die
// Libre-Einstellungen im NAND (WLAN, Name) und startet neu; danach öffnet das Gerät den Einrichtungs-Zugangspunkt.
// Anders als Harman bleiben Afterparty und sein Autostart in /data (sonst wäre Afterparty weg).
var invokeErase = &eraseSpec{
	VendorData: "/data",
	// Autostart (dnsmasq.conf und was es nennt) und die Verweise der Umbenennungen (migrate.sh entfernt sie selbst)
	VendorKeep: []string{"dnsmasq.conf", "afterparty-dns", ".afterparty-migrate", "invoke", "leuchtfeuer", "leuchtfeuer-dns",
		"leuchtfeuer-sendspin"},
	// Werksdaten; Kalibrierung samt Vorgaben der Libre-Einstellungen (FENV.bin); Konfiguration der Hersteller-Software
	Untouched: []string{"/factory_setting", "/caldata", "/config"},
	Feedback: [][]string{{"test-wamp-client", "-c", "com.harman.ledOff"},
		{"test-wamp-client", "-c", "com.harman.ledSet", "-a", `{"pos_args":["front"],"nam_args":{"mode":"fast-blink","color":"white"}}`}},
	Stop:    [][]string{{"stop", "podium"}},
	Network: []string{"SetFacDefault"},
	// dieselben Libre-Einstellungen, die SetFacDefault löscht: "getenv <Name>" (testenv) zeigt "ENV: Value found
	// <Name> : <Wert>" oder "ENV: ERROR <Name> not found"
	NetCheck:   []string{"getenv"},
	NetKeys:    append([]string{"ssid", "passphrase"}, numbered("HN_SSID_", 8)...),
	HoldButton: "reset-long",
	SetupNet:   "192.168.43.0/24",
}

func numbered(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = prefix + strconv.Itoa(i)
	}
	return out
}

const (
	invokeRingDev  = "/dev/i2c-0"
	invokeRingAddr = 0x36
)

func init() {
	registerTarget(target{
		Package: "invoke",
		ID:      "invoke", Manufacturer: "Harman Kardon", Model: "Invoke", DefaultName: "HK Invoke",
		MixerCard: "0", MirrorCtl: "system", TempPath: "/sys/class/hwmon/hwmon0/device/tsen_temp", TempDiv: 1, WifiIface: "wlan0",
		SoundDirs:   []string{"/usr/share", "/usr/local/share", "/etc", "/opt"},
		Link:        "audio-ui (WAMP)",
		UpdateFiles: []string{"podium.conf"},
		ZoneLink:    "/data/localtime", // /etc/localtime zeigt dorthin
		ButtonNames: []string{"mic", "bluetooth", "volumeup", "volumedown", "reset", "play", "mute"},
		Cues:        invokeCues,
		// Die Ausgabe (I2S, Verstärker) knackt bei jedem Start; nach der ersten Nutzung offen halten (output_keep.go)
		OutputKeep: &outputKeepSpec{Status: "/proc/asound/card1/pcm0p/sub0/status", PCM: "afterparty_sink", Format: "S32_LE", Prime: 4096 * 8},
		// podium ist ein Verweis auf cortana; Bind-Mounts und vendor.map nennen die Datei selbst. Gong: aus dem
		// "Nachdenken" der entfernten Cortana-App (sonst nie zu hören) C5-G5-C5-G5, in C-Dur und im Klang wie
		// Kopplung/Verbunden/Abbruch (S_307/S_308/S_304); auf deren Lautheit (-26 LUFS wie S_307) angehoben.
		StartSound: &startSoundSpec{Path: "/usr/share/sounds/cortana/S_311_d_pluggedin.wav",
			Chime: "/usr/share/sounds/cortana/S_104_c_thinking.wav", From: 0.51, To: 1.55, Fade: 0.08, GainDB: 4},
		Erase:     invokeErase,
		newVolume: func(a *app) audioCtl { return newVolumeCtl(invokeHub()) },
		start:     startInvoke,
		linkOK:    func(a *app) bool { return invokeHub().Connected() },
		buttons:   true,
		vendorMic: &vendorMicSpec{ // "mucmute" is the vendor's spelling
			saved: func() (bool, error) { return fileExists("/data/audio-ui/mucmute") },
			live:  func() (bool, error) { return switchMuted("0", "mic") },
			again: func(f func()) { invokeHub().OnConnect(f) }},
		ring: &ringSpec{
			writer: func() ringWriter { return &ringI2C{} },
			led:    func(a *app) ledAPI { return &ledHW{h: invokeHub()} },
		},
	})
}

var (
	hubOnce sync.Once
	hubConn *hub
)

// invokeHub: der Router der Hersteller-Software (einmal angelegt).
func invokeHub() *hub {
	hubOnce.Do(func() { hubConn = newHub() })
	return hubConn
}

func startInvoke(a *app) {
	h := invokeHub()
	h.Subscribe(invokeWAMP.InputEvent, buttonQueue(a))
	if a.mix != nil {
		h.Subscribe(invokeWAMP.VolumeChanged, func([]any) { a.mix.Kick() })
		h.Subscribe(invokeWAMP.MuteChanged, func([]any) { a.mix.Kick() })
	}
	go h.Run()
}

// buttonQueue: Tastendrücke der Reihe nach, aber nicht im Empfänger der Ereignisse: der liest auch die Antworten, auf die
// eine Aktion wartet (Lautstärke setzen fragt erst nach der jetzigen); sie bekäme keine und gäbe nach Sekunden auf.
func buttonQueue(a *app) func(args []any) {
	q := make(chan [2]string, 32)
	go func() {
		for b := range q {
			a.onButton(b[0], b[1])
		}
	}()
	return func(args []any) {
		if len(args) < 1 {
			return
		}
		name, _ := args[0].(string)
		val := ""
		if len(args) > 1 {
			val = fmt.Sprint(args[1])
		}
		select {
		case q <- [2]string{name, val}:
		default:
			logf("Button %s/%s dropped: earlier presses are still being handled", name, val)
		}
	}
}

// ---- Lautstärke über audio-ui ----

type volumeRPC interface {
	Call(string, ...any) ([]any, error)
	CallKw(string, map[string]any, ...any) ([]any, map[string]any, error)
}

type volumeCtl struct {
	h              volumeRPC
	mu             sync.Mutex
	commandMu      sync.Mutex // serialize each read/adjust transaction with other commands
	volumeRevision uint64     // native field events, including duplicates
	muteRevision   uint64
	vol            int
	muted          bool
	known          bool
	onChg          func()
}

func newVolumeCtl(h *hub) *volumeCtl {
	v := &volumeCtl{h: h}
	h.Subscribe(invokeWAMP.VolumeChanged, func(a []any) {
		if len(a) >= 2 {
			if g, _ := a[0].(string); g == "music" {
				v.set(toInt(a[1]), nil)
			}
		}
	})
	h.Subscribe(invokeWAMP.MuteChanged, func(a []any) {
		if len(a) >= 1 {
			if m, ok := a[0].(bool); ok {
				v.set(-1, &m)
			}
		}
	})
	h.OnConnect(v.resync)
	return v
}

func (v *volumeCtl) OnChange(f func()) { v.mu.Lock(); v.onChg = f; v.mu.Unlock() }

func (v *volumeCtl) set(vol int, mute *bool) {
	v.mu.Lock()
	if vol >= 0 {
		v.volumeRevision++
	}
	if mute != nil {
		v.muteRevision++
	}
	cb := v.applyLocked(vol, mute)
	v.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// applyLocked updates the cache without publishing unchanged state. Native WAMP
// events are the normal source of updates; RPC results may be older than events
// already delivered by the reader and must not overwrite them.
func (v *volumeCtl) applyLocked(vol int, mute *bool) func() {
	changed := vol >= 0 && (!v.known || vol != v.vol) || mute != nil && *mute != v.muted
	if vol >= 0 {
		v.vol = vol
		v.known = true
	}
	if mute != nil {
		v.muted = *mute
	}
	if changed {
		return v.onChg
	}
	return nil
}

func (v *volumeCtl) Get() (int, bool, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.vol, v.muted, v.known
}

// volumeRetry: nach dem Booten antwortet audio-ui erst Sekunden nach dem WAMP-Router (der Hook startet die
// Harman-Dienste beim Start neu). Ohne Wiederholung bliebe die Lautstärke bis zur ersten Änderung unbekannt:
// Home Assistant zeigte 0, Music Assistant 100, und "lauter" dort hätte von diesem falschen Wert aus gerechnet.
var volumeRetry = struct {
	n    int
	wait time.Duration
	slow time.Duration // danach
}{20, 3 * time.Second, 15 * time.Second}

// resync liest den Zustand nach jeder (Wieder-)Verbindung, bis audio-ui antwortet.
func (v *volumeCtl) resync() {
	for i := 1; !v.refresh(); i++ {
		if _, _, known := v.Get(); known && i >= volumeRetry.n {
			return // inzwischen durch ein Ereignis bekannt
		}
		wait := volumeRetry.wait
		if i == volumeRetry.n {
			logf("Volume: no answer from the speaker's volume service after %d tries, still trying", i)
		}
		if i >= volumeRetry.n {
			wait = volumeRetry.slow
		}
		time.Sleep(wait)
	}
}

// refresh liest den aktuellen Zustand (volumeGet liefert ihn als Schlüssel-Wert-Struktur); false: keine Antwort.
func (v *volumeCtl) refresh() bool {
	v.mu.Lock()
	volumeRevision, muteRevision := v.volumeRevision, v.muteRevision
	v.mu.Unlock()
	_, kw, err := v.h.CallKw(invokeWAMP.VolumeGet, nil)
	if err != nil || kw == nil {
		return false
	}
	if m := toStrMap(kw["music"]); m != nil {
		volume, ok := m["volume"]
		if !ok || volume == nil {
			return false
		}
		mute := toInt(m["mute"]) != 0
		v.mu.Lock()
		n, muteValue := -1, (*bool)(nil)
		if v.volumeRevision == volumeRevision {
			n = toInt(volume)
		}
		if v.muteRevision == muteRevision {
			muteValue = &mute
		}
		cb := v.applyLocked(n, muteValue)
		v.mu.Unlock()
		if cb != nil {
			cb()
		}
		return true
	}
	return false
}

// Adjust ändert die Lautstärke um delta Prozentpunkte (audio-ui begrenzt auf 0..100).
func (v *volumeCtl) Adjust(delta int) error {
	v.commandMu.Lock()
	defer v.commandMu.Unlock()
	_, err := v.h.Call(invokeWAMP.VolumeAdjust, delta)
	return err
}

// SetVolume setzt die Lautstärke absolut (Differenz zum aktuellen Wert).
func (v *volumeCtl) SetVolume(target int) error {
	v.commandMu.Lock()
	defer v.commandMu.Unlock()
	target = clamp(target, 0, 100)
	// VolumeAdjust(0) is still a command and can emit a stale intermediate
	// volume event. Use the actual read-only API instead.
	_, kw, err := v.h.CallKw(invokeWAMP.VolumeGet, nil)
	if err != nil {
		return err
	}
	m := toStrMap(kw["music"])
	value, ok := m["volume"]
	if !ok || value == nil {
		return errors.New("volumeGet returned no music volume")
	}
	cur := toInt(value)
	if cur == target {
		return nil
	}
	_, err = v.h.Call(invokeWAMP.VolumeAdjust, target-cur)
	return err
}

func (v *volumeCtl) SetMute(m bool) error {
	v.commandMu.Lock()
	defer v.commandMu.Unlock()
	_, err := v.h.Call(invokeWAMP.MuteSet, m)
	return err
}

func (v *volumeCtl) ToggleMute() error {
	v.commandMu.Lock()
	defer v.commandMu.Unlock()
	_, err := v.h.Call(invokeWAMP.MuteToggle)
	return err
}

// ---- Ring-Animationen über audio-ui/mcu-interface ----

type ledHW struct{ h *hub }

func (l *ledHW) Animate(name string, repeat bool) {
	p, ok := invokeAnimations[name]
	if !ok {
		return
	}
	var kw map[string]any
	if repeat {
		kw = map[string]any{"repeat": true}
	}
	go l.h.CallKw(invokeWAMP.LEDAnimate, kw, p)
}

func (l *ledHW) Off() { go l.h.Call(invokeWAMP.LEDOff) }

// ---- einzelne Ring-Bilder über I²C ----

type ringI2C struct {
	f      *os.File
	errLog time.Time
}

const (
	i2cSlave      = 0x0703
	i2cSlaveForce = 0x0706
)

func (r *ringI2C) Write(fr *ringFrame) error {
	if r.f == nil {
		f, err := os.OpenFile(invokeRingDev, os.O_RDWR, 0)
		if err != nil {
			return r.fail(err)
		}
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), i2cSlave, invokeRingAddr); e != 0 {
			if _, _, e = syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), i2cSlaveForce, invokeRingAddr); e != 0 {
				f.Close()
				return r.fail(e)
			}
		}
		r.f = f
	}
	var b [2 + 13*3]byte // 13 LEDs, die Muster nutzen 12 (vizLEDs)
	b[0], b[1] = 0x0e, 0x01
	for i := range fr {
		copy(b[2+i*3:], fr[i][:])
	}
	if _, err := r.f.Write(b[:]); err != nil {
		r.f.Close()
		r.f = nil
		return r.fail(err)
	}
	return nil
}

func (r *ringI2C) fail(err error) error {
	if time.Since(r.errLog) > time.Minute {
		r.errLog = time.Now()
		logf("Light ring (I2C): %v", err)
	}
	return errors.Join(errors.New("light ring"), err)
}
