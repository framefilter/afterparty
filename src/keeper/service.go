package main

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// service: what the header of services/<name>.sh says ("# group:", "# default:", "# requires:"; first 12 lines). The same
// rules as svc_on and svc_ready in hook.sh, which opens the ports, and services.go in afterpartyd, which shows them.
type service struct {
	name, path              string
	group, def, requirement string
}

func readService(path string) (service, error) {
	s := service{path: path, name: strings.TrimSuffix(filepath.Base(path), ".sh")}
	f, err := os.Open(path)
	if err != nil {
		return s, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for i := 0; i < 12 && sc.Scan(); i++ {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		field := map[string]*string{"# group": &s.group, "# default": &s.def, "# requires": &s.requirement}[k]
		if field != nil && *field == "" {
			*field = strings.TrimSpace(v)
		}
	}
	return s, nil
}

// readServices: every executable script, in the order of their names (bluetooth-1 before bluetooth-2).
func readServices(dir string) []service {
	files, _ := filepath.Glob(filepath.Join(dir, "*.sh"))
	sort.Strings(files)
	var out []service
	for _, f := range files {
		if fi, err := os.Stat(f); err != nil || !fi.Mode().IsRegular() || fi.Mode()&0o111 == 0 {
			continue
		}
		if s, err := readService(f); err == nil {
			out = append(out, s)
		}
	}
	return out
}

// readConfig: the lines KEY="value" of the settings file. It is a shell file, but afterpartyd reads and writes it the same
// way, without running it.
func readConfig(path string) map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(l), "export "), "=")
		if !ok || strings.HasPrefix(k, "#") {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') {
			if end := strings.IndexByte(v[1:], v[0]); end >= 0 {
				v = v[1 : 1+end]
			}
		} else if end := strings.IndexAny(v, " \t;"); end >= 0 {
			v = v[:end] // KEY=on # comment
		}
		out[k] = v
	}
	return out
}

func (s service) enabled(cfg map[string]string) bool {
	if s.group == "" || s.group == "core" {
		return true
	}
	v := cfg["SERVICE_"+strings.ToUpper(strings.ReplaceAll(s.group, "-", "_"))]
	if v == "" && s.group == "airplay" {
		v = cfg["AIRPLAY"] // the switch from before there was one per service
	}
	if v == "" {
		v = s.def
	}
	return v != "off"
}

// installed: every program it requires is there; of "a|b" one is enough.
func (s service) installed(bin string) bool {
	for _, need := range strings.FieldsFunc(s.requirement, func(r rune) bool { return r == ' ' || r == ',' }) {
		found := false
		for _, p := range strings.Split(need, "|") {
			_, own := exec.LookPath(filepath.Join(bin, p))
			_, sys := exec.LookPath(p)
			found = found || own == nil || sys == nil
		}
		if !found {
			return false
		}
	}
	return true
}
