package main

import (
	"bufio"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// "Alle Einstellungen löschen" (intern: erase): alles, was der Besitzer eingestellt hat, kommt weg, und der
// Lautsprecher startet unkonfiguriert wie nach dem Flashen; die installierte Afterparty-Fassung samt
// Rücknahme-Kopie (.prev) bleibt. Dieser Teil bestimmt nur, was gelöscht, zurückgesetzt und behalten wird
// (erasePlan); erase_run.go führt es aus, erase_hold.go und erase_web.go lösen es aus.
//
// Bleibt: jede Datei des Pakets (lib/afterparty-manifest.sha256), Update-Zustand und Rücknahme-Kopie, die
// SSH-Host-Schlüssel dieser Installation, die Sperre des offenen adb-Ports, die Notbremse, das Original des
// Autostarts. Zurückgesetzt: config (Vorgaben, der Update-Schlüssel bleibt), authorized_keys (leer), der
// Bluetooth-Name in bluez/etc/bluetooth/main.conf. Alles andere unter dataDir wird gelöscht, auch Unbekanntes.
// Daten der Hersteller-Software (Invoke: /data, wie ihr eigenes Zurücksetzen) werden bis auf Afterparty und
// seinen Autostart geleert; Gerätedaten (Kalibrierung, MAC, /factory_setting) fasst nichts davon an.

// Bezeichnung für Besitzer, an genau einer Stelle je Sprache (Protokoll, Fehlermeldungen). Die Oberfläche hat
// ihre eigene an einer Stelle: ERASE_TEXT in web/pages/settings.js.
const (
	eraseLabelEn = "Erase all settings"
	eraseLabelDe = "Alle Einstellungen löschen"
)

// eraseSpec: was ein Zielgerät dazu beiträgt (target.Erase).
type eraseSpec struct {
	VendorData string     // Daten der Hersteller-Software, die mit geleert werden ("" = keine)
	VendorKeep []string   // Namen darin, die bleiben (Afterparty selbst und sein Autostart)
	Untouched  []string   // nur zur Anzeige in der Probe: Gerätedaten, die nie angefasst werden
	Feedback   [][]string // Anzeige am Gerät wie beim Zurücksetzen des Herstellers (Fehler egal)
	Stop       [][]string // vor dem Löschen anhalten (Hersteller-Dienste, die /data beschreiben)
	Network    []string   // löscht die Einstellungen der Hersteller-Software samt WLAN und startet neu
	NetCheck   []string   // liest eine dieser Einstellungen (+ Name): nach dem Neustart prüfen, ob das WLAN weg ist
	NetKeys    []string   // die Namen, die danach leer sein müssen
	HoldButton string     // Tastenname des langen Drucks, der den Countdown startet ("" = keiner)
	SetupNet   string     // Netz des Einrichtungs-Zugangspunkts: von dort kein erstes Passwort und keine Weboberfläche
}

type eraseAct int

const (
	actKeep eraseAct = iota
	actReset
	actDelete
)

func (a eraseAct) String() string { return [...]string{"keep", "reset", "erase"}[a] }

// eraseEntry: eine Zeile des Plans. Path relativ zu seinem Bereich, Verzeichnisse mit "/" am Ende.
type eraseEntry struct {
	Path  string
	Act   eraseAct
	Why   string // englisch (Probe)
	Files int    // Dateien darunter (Verzeichnisse)
}

type erasePlan struct {
	Dir      string       // dataDir
	Vendor   string       // Daten der Hersteller-Software ("" = keine)
	Package  int          // Dateien des Pakets, die bleiben
	Own      []eraseEntry // unter Dir (ohne die Paketdateien)
	Others   []eraseEntry // unter Vendor
	Problem  string       // Grund, warum nicht gelöscht werden darf (englisch); "" = in Ordnung
	Errors   []string     // Verzeichnisse, die sich nicht lesen ließen (ihr Inhalt bliebe: zählt als nicht gelöscht)
	Network  []string     // Programm für WLAN und Neustart (nil = keines)
	NetFound bool         // Programm vorhanden
}

// Namen direkt unter dataDir, die bleiben, mit Grund.
var eraseKeepTop = map[string]string{
	".prev": "update rollback copy", ".stage": "update in progress", ".stage-web": "update in progress",
	".remove": "update in progress", "update-pending": "update state", "update-rolledback": "update state",
	"update-heldback": "update state", "update-reported": "update state", "update-applying": "update state",
	"host_ed25519": "SSH host key of this install", "host_ecdsa": "SSH host key of this install",
	"host_ed25519.pub": "SSH host key of this install", "host_ecdsa.pub": "SSH host key of this install",
	".links-drop-next": "state of the rename to Afterparty",
	"disable-adb":      "keeps the open vendor debug port closed", "disable-hook": "emergency brake",
	"dnsmasq.conf.orig": "vendor original of the autostart file",
	eraseMarker:         "marker of this erase", passwordOpenName: "marker: the next sign-in sets the password",
}

// Pfade, die auf Vorgaben zurückgesetzt statt gelöscht werden.
var eraseResetPaths = map[string]string{
	"config":                        "settings back to the defaults, the update key stays",
	"authorized_keys":               "emptied: no SSH key can sign in",
	"bluez/etc/bluetooth/main.conf": "Bluetooth name back to the default",
}

// erasePrev: an update with install.sh (--config, a new key) keeps the ones from before in the rollback copy.
var erasePrev = []string{".prev/config", ".prev/authorized_keys", ".prev/esphome.key", ".prev/ports.local"}

// Verzeichnisse, deren Inhalt gelöscht wird, die aber bleiben (Dienste erwarten sie).
var eraseKeepDirs = map[string]bool{"log": true, "bluez/var": true}

// eraseReadDir: os.ReadDir (Tests lassen es scheitern; als root scheitert es an Rechten nie).
var eraseReadDir = os.ReadDir

const manifestRel = "lib/afterparty-manifest.sha256"

// readManifest: Pfade des Pakets (relativ, ohne "./").
func readManifest(dir string) (map[string]bool, error) {
	f, err := os.Open(filepath.Join(dir, manifestRel))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m := map[string]bool{manifestRel: true}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		p := strings.Fields(sc.Text())
		if len(p) == 3 && strings.HasPrefix(p[2], "./") {
			m[path.Clean(p[2][2:])] = true
		}
	}
	return m, sc.Err()
}

// buildErasePlan liest nur (auch die Probe nutzt ihn).
func buildErasePlan(dir string, spec *eraseSpec) erasePlan {
	p := erasePlan{Dir: dir}
	pkg, err := readManifest(dir)
	switch {
	case err != nil:
		p.Problem = "package list " + manifestRel + " missing (" + err.Error() + "): install an update first"
	case !pkg["bin/afterpartyd"] || !pkg["hook.sh"]:
		p.Problem = "package list " + manifestRel + " is incomplete: install an update first"
	}
	if p.Problem != "" {
		return p
	}
	dirs := map[string]bool{} // Verzeichnisse mit Paketdateien oder Zurückgesetztem: darin einzeln entscheiden
	for f := range pkg {
		addParents(dirs, f)
	}
	for f := range eraseResetPaths {
		addParents(dirs, f)
	}
	p.walkOwn(dir, "", pkg, dirs)
	for _, n := range erasePrev { // the rest of the rollback copy stays; going back would bring these back
		if _, err := os.Lstat(filepath.Join(dir, n)); err == nil {
			p.Own = append(p.Own, eraseEntry{Path: n, Act: actDelete, Why: "older settings and keys in the rollback copy"})
		}
	}
	if spec != nil {
		p.Network = spec.Network
		p.NetFound = len(spec.Network) > 0 && programExists(spec.Network[0])
		if v := vendorRoot(dir, spec.VendorData); v != "" {
			p.Vendor = v
			var err error
			if p.Others, err = vendorEntries(v, dir, spec.VendorKeep); err != nil {
				p.Errors = append(p.Errors, err.Error())
			}
		}
	}
	return p
}

func addParents(dirs map[string]bool, f string) {
	for d := path.Dir(f); d != "."; d = path.Dir(d) {
		dirs[d] = true
	}
}

// walkOwn ordnet ein Verzeichnis unter dataDir ein (rel "" = dataDir selbst).
func (p *erasePlan) walkOwn(dir, rel string, pkg, dirs map[string]bool) {
	ents, err := eraseReadDir(filepath.Join(dir, rel))
	if err != nil {
		p.Errors = append(p.Errors, err.Error())
		return
	}
	for _, e := range ents {
		r := path.Join(rel, e.Name())
		why, keep := eraseKeepTop[r]
		switch {
		case keep && rel == "":
			p.Own = append(p.Own, eraseEntry{Path: slashDir(r, e), Act: actKeep, Why: why, Files: countFiles(filepath.Join(dir, r))})
		case eraseResetPaths[r] != "" && !e.IsDir():
			p.Own = append(p.Own, eraseEntry{Path: r, Act: actReset, Why: eraseResetPaths[r]})
		case e.IsDir() && (dirs[r] || eraseKeepDirs[r]):
			if eraseKeepDirs[r] && !dirs[r] {
				if n := countFiles(filepath.Join(dir, r)); n > 0 {
					p.Own = append(p.Own, eraseEntry{Path: r + "/*", Act: actDelete, Why: "contents (the folder stays)", Files: n})
				}
				continue
			}
			p.walkOwn(dir, r, pkg, dirs)
		case pkg[r] && e.Type().IsRegular():
			p.Package++
		default:
			p.Own = append(p.Own, eraseEntry{Path: slashDir(r, e), Act: actDelete, Why: ownWhy(r), Files: countFiles(filepath.Join(dir, r))})
		}
	}
}

// ownWhy: Grund einer gelöschten Datei unter dataDir (bekannte Namen, sonst allgemein).
func ownWhy(r string) string {
	known := map[string]string{
		"afterpartyd.json": "settings of the web interface", "afterpartyd.json.prev": "settings of the web interface",
		"sessions.json": "browser sign-ins", "tokens.json": "API keys", "secret.key": "key of stored service passwords",
		"esphome.key": "Home Assistant (ESPHome) encryption key", "web-tls.crt": "own HTTPS certificate",
		"web-tls.key": "own HTTPS certificate", "acme": "Let's Encrypt account and certificates",
		"initial-password": "generated web password", "wake-custom": "own wake words", "sounds": "own sounds",
		"librespot-cache": "Spotify login", "sendspin": "Sendspin identity", "sendspin-cli": "Sendspin identity and pairings", "sendspin-server": "address of Music Assistant",
		"hostname": "network name", "output.conf": "chosen output", "ports.local": "own firewall ports",
		"ports.afterpartyd": "ports opened for Home Assistant", "firewall-from.confirmed": "firewall sources",
		"hook.log": "log", "hook.log.1": "log", "updates": "update files put here by hand", "tidal": "Tidal state",
		"quiet-boot": "state", "watchdog-unstable": "state",
		"alarm-state.json": "alarm state", "alarm-volume.json": "volume before an alarm", eraseResultName: "result of the last erase",
	}
	if w, ok := known[strings.TrimSuffix(r, "/")]; ok {
		return w
	}
	if strings.HasSuffix(r, ".bak") {
		return "leftover copy"
	}
	if d, _, ok := strings.Cut(r, "/"); ok && known[d] != "" {
		return known[d]
	}
	return "not part of the package"
}

func slashDir(r string, e fs.DirEntry) string {
	if e.IsDir() {
		return r + "/"
	}
	return r
}

// countFiles: Dateien (auch Verweise) unter p, ohne Verweisen zu folgen; 0 für eine Datei.
func countFiles(p string) int {
	n := 0
	filepath.WalkDir(p, func(q string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && q != p {
			n++
		}
		return nil
	})
	return n
}

// vendorRoot: Bereich der Hersteller-Software, nur wenn dataDir unmittelbar darin liegt (auf dem Invoke
// /data/afterparty in /data). Sonst (andere Anordnung, Tests mit eigenem dataDir) bleibt er unberührt.
func vendorRoot(dir, root string) string {
	if root == "" {
		return ""
	}
	r, err1 := filepath.EvalSymlinks(root)
	d, err2 := filepath.EvalSymlinks(dir)
	if err1 != nil || err2 != nil || r == "/" || filepath.Dir(d) != r {
		return ""
	}
	return root
}

func vendorEntries(root, dir string, keep []string) ([]eraseEntry, error) {
	ents, err := eraseReadDir(root)
	if err != nil {
		return nil, err
	}
	k := map[string]bool{filepath.Base(dir): true}
	for _, n := range keep {
		k[n] = true
	}
	var out []eraseEntry
	for _, e := range ents {
		n := e.Name()
		ent := eraseEntry{Path: slashDir(n, e), Act: actDelete, Why: "vendor data", Files: countFiles(filepath.Join(root, n))}
		if k[n] {
			ent.Act, ent.Why = actKeep, "Afterparty and its autostart"
		} else if n == filepath.Base(dir)+"-sendspin" {
			ent.Why = "Sendspin identity and pairings" // services/sendspin.sh legt es neu an
		}
		out = append(out, ent)
	}
	return out, nil
}

func programExists(p string) bool {
	if strings.Contains(p, "/") {
		st, err := os.Stat(p)
		return err == nil && !st.IsDir()
	}
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if st, err := os.Stat(filepath.Join(d, p)); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// print: die Probe (afterpartyd -erase-dry-run). Nur Namen und Anzahlen, nie Inhalte.
func (p erasePlan) print(w io.Writer, spec *eraseSpec) {
	fmt.Fprintf(w, "%s: dry run, nothing is changed\n", eraseLabelEn)
	if p.Problem != "" {
		fmt.Fprintf(w, "\nREFUSED: %s\n", p.Problem)
		return
	}
	fmt.Fprintf(w, "\nAfterparty (%s):\n  keep   %d package files (%s)\n", p.Dir, p.Package, manifestRel)
	printEntries(w, p.Own)
	if p.Vendor != "" {
		fmt.Fprintf(w, "\nVendor data (%s):\n", p.Vendor)
		printEntries(w, p.Others)
	}
	if len(p.Errors) > 0 {
		fmt.Fprintf(w, "\nCANNOT READ (the erase would count as incomplete):\n")
		for _, e := range p.Errors {
			fmt.Fprintf(w, "  %s\n", e)
		}
	}
	if spec != nil && len(spec.Untouched) > 0 {
		fmt.Fprintf(w, "\nNever touched:\n")
		for _, u := range spec.Untouched {
			state := "present"
			if _, err := os.Lstat(u); err != nil {
				state = "not found"
			}
			fmt.Fprintf(w, "  keep   %s (%s)\n", u, state)
		}
	}
	fmt.Fprintf(w, "\nWi-Fi and restart:\n")
	switch {
	case len(p.Network) == 0:
		fmt.Fprintf(w, "  none on this device: the speaker restarts and keeps its network\n")
	case !p.NetFound:
		fmt.Fprintf(w, "  %s NOT FOUND: the speaker would restart and keep its Wi-Fi\n", p.Network[0])
	default:
		fmt.Fprintf(w, "  %s (vendor): erases the vendor settings including Wi-Fi and restarts into setup mode\n", strings.Join(p.Network, " "))
	}
	fmt.Fprintf(w, "\nAfterwards: the web page asks for a new password; add the speaker to Home Assistant again.\n")
}

func printEntries(w io.Writer, es []eraseEntry) {
	sort.SliceStable(es, func(i, j int) bool { return es[i].Act < es[j].Act })
	for _, e := range es {
		n := ""
		if e.Files > 0 {
			n = fmt.Sprintf(", %d files", e.Files)
		}
		fmt.Fprintf(w, "  %-6s %s (%s%s)\n", e.Act, e.Path, e.Why, n)
	}
}
