// btagent: BlueZ-Agent für den Invoke als reinen Lautsprecher ohne Bedienelemente.
//   - nimmt Kopplungen an (NoInputNoOutput / Just Works), solange das Fenster offen ist oder wir selbst koppeln,
//   - markiert gekoppelte Geräte als vertraut, damit sie sich selbst wieder verbinden dürfen,
//   - hält den Adapter eingeschaltet, sichtbar und koppelbereit (nach Knopfdruck oder dauerhaft),
//   - gleicht die Handy-Lautstärke mit dem Drehrad ab (volume.go),
//   - meldet Titel und Wiedergabezustand des Handys an afterpartyd und hält es auf Befehl an (media.go),
//   - koppelt und verbindet Bluetooth-Lautsprecher als Ausgabe (sink.go).
//
// Läuft dauerhaft und holt alles nach, wenn bluetoothd neu startet.
package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	agentPath = dbus.ObjectPath("/afterparty/agent")
	bluez     = "org.bluez"
)

var (
	name    = flag.String("name", "HK Invoke", "Anzeigename")
	adapter = flag.String("adapter", "hci0", "Adapter")
	pairing = flag.String("pairing", "button", "button = nur nach Druck auf den Bluetooth-Knopf koppelbereit, always = dauerhaft")
	window  = flag.Duration("pairing-window", 5*time.Minute, "Dauer des Pairing-Fensters nach dem Knopfdruck")
	bus     *dbus.Conn
)

type agent struct{}

var errRejected = dbus.NewError("org.bluez.Error.Rejected", []any{"no pairing now"})

// refuse: pairing only while the window is open, or with a speaker this program is just pairing with. The kernel asks us even
// while the adapter is not pairable, if the other side wants no lasting bond.
func refuse(d dbus.ObjectPath) *dbus.Error {
	if pw.isOpen() || sinks.pairingWith(d) {
		return nil
	}
	log.Printf("Pairing refused, the window is closed: %s", d)
	return errRejected
}

// isPaired: replaceable for tests
var isPaired = func(d dbus.ObjectPath) bool {
	v, err := bus.Object(bluez, d).GetProperty("org.bluez.Device1.Paired")
	paired, _ := v.Value().(bool)
	return err == nil && paired
}

func (agent) Release() *dbus.Error { return nil }
func (agent) RequestPinCode(d dbus.ObjectPath) (string, *dbus.Error) {
	if err := refuse(d); err != nil {
		return "", err
	}
	log.Printf("PIN requested by %s", d)
	return "0000", nil
}
func (agent) DisplayPinCode(d dbus.ObjectPath, pin string) *dbus.Error { return nil }
func (agent) RequestPasskey(d dbus.ObjectPath) (uint32, *dbus.Error)   { return 0, refuse(d) }
func (agent) DisplayPasskey(d dbus.ObjectPath, p uint32, e uint16) *dbus.Error {
	return nil
}
func (agent) RequestConfirmation(d dbus.ObjectPath, p uint32) *dbus.Error {
	if err := refuse(d); err != nil {
		return err
	}
	log.Printf("Pairing confirmed: %s", d)
	trust(d)
	return nil
}
func (agent) RequestAuthorization(d dbus.ObjectPath) *dbus.Error {
	if err := refuse(d); err != nil {
		return err
	}
	log.Printf("Pairing authorized: %s", d)
	trust(d)
	return nil
}
func (agent) AuthorizeService(d dbus.ObjectPath, uuid string) *dbus.Error {
	if !isPaired(d) {
		if err := refuse(d); err != nil {
			return err
		}
	}
	log.Printf("Service %s allowed for %s", uuid, d)
	return nil
}
func (agent) Cancel() *dbus.Error { return nil }

func setProp(path dbus.ObjectPath, iface, prop string, v any) error {
	return bus.Object(bluez, path).Call("org.freedesktop.DBus.Properties.Set", 0, iface, prop, dbus.MakeVariant(v)).Err
}

// trust: replaceable for tests
var trust = func(dev dbus.ObjectPath) {
	if err := setProp(dev, "org.bluez.Device1", "Trusted", true); err != nil {
		log.Printf("Trusted %s: %v", dev, err)
	}
}

func registerAgent() {
	mgr := bus.Object(bluez, "/org/bluez")
	if err := mgr.Call("org.bluez.AgentManager1.RegisterAgent", 0, agentPath, "NoInputNoOutput").Err; err != nil {
		if e, ok := err.(dbus.Error); ok && e.Name == "org.bluez.Error.AlreadyExists" {
			return
		}
		return // bluetoothd noch nicht da; nächster Durchlauf
	}
	if err := mgr.Call("org.bluez.AgentManager1.RequestDefaultAgent", 0, agentPath).Err; err != nil {
		log.Printf("RequestDefaultAgent: %v", err)
		return
	}
	log.Printf("Agent registered (NoInputNoOutput)")
}

// tick gleicht Adapter-Einstellungen und Vertrauensliste ab.
func tick() {
	registerAgent()
	path := dbus.ObjectPath("/org/bluez/" + *adapter)
	pw.check()
	pw.writeState()
	open := pw.isOpen()
	want := map[string]any{
		"Powered": true, "Alias": *name, "Discoverable": open,
		"DiscoverableTimeout": uint32(0), "Pairable": open, "PairableTimeout": uint32(0),
	}
	var props map[string]dbus.Variant
	if err := bus.Object(bluez, path).Call("org.freedesktop.DBus.Properties.GetAll", 0, "org.bluez.Adapter1").Store(&props); err != nil {
		return
	}
	// Powered zuerst, die übrigen Werte verlangen einen eingeschalteten Adapter
	for _, k := range []string{"Powered", "Alias", "Pairable", "PairableTimeout", "Discoverable", "DiscoverableTimeout"} {
		if cur, ok := props[k]; !ok || cur.Value() != want[k] {
			if err := setProp(path, "org.bluez.Adapter1", k, want[k]); err != nil {
				log.Printf("Set %s: %v", k, err)
			} else {
				log.Printf("%s = %v", k, want[k])
			}
		}
	}
	var objs map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	if err := bus.Object(bluez, "/").Call("org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&objs); err != nil {
		return
	}
	for p, ifs := range objs {
		d, ok := ifs["org.bluez.Device1"]
		if !ok {
			continue
		}
		if paired, _ := d["Paired"].Value().(bool); paired {
			if tr, _ := d["Trusted"].Value().(bool); !tr {
				log.Printf("Device %v trusted", d["Address"].Value())
				trust(p)
			}
		}
	}
}

// stopOnSignal: Bluetooth aus (der Hook beendet btagent) schließt ein offenes Fenster, damit der Ring aufhört.
func stopOnSignal() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGTERM, syscall.SIGINT)
	<-ch
	pw.stop()
	time.Sleep(300 * time.Millisecond) // Rückmeldung an afterpartyd abschicken lassen
	os.Exit(0)
}

func main() {
	flag.Parse()
	var err error
	for {
		if bus, err = dbus.ConnectSystemBus(); err == nil {
			break
		}
		log.Printf("D-Bus: %v", err)
		time.Sleep(3 * time.Second)
	}
	if err := bus.Export(agent{}, agentPath, "org.bluez.Agent1"); err != nil {
		log.Fatal(err)
	}
	pw.always, pw.window = *pairing == "always", *window
	log.Printf("Bluetooth pairing: %s", *pairing)
	setupBus()
	go stopOnSignal()
	go volumeLoop()
	for {
		tick()
		media.poll()
		sinks.tick()
		time.Sleep(2 * time.Second)
	}
}
