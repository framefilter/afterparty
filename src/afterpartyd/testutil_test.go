package main

import (
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Nachbildungen für Tests ohne Gerät.

type fakeVol struct {
	mu    sync.Mutex
	vol   int
	muted bool
	sets  []int
}

func (f *fakeVol) OnChange(func()) {}

func (f *fakeVol) Get() (int, bool, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.vol, f.muted, true
}
func (f *fakeVol) Adjust(d int) error {
	f.mu.Lock()
	f.vol = clamp(f.vol+d, 0, 100)
	f.mu.Unlock()
	return nil
}
func (f *fakeVol) SetVolume(v int) error {
	f.mu.Lock()
	f.vol = clamp(v, 0, 100)
	f.sets = append(f.sets, f.vol)
	f.mu.Unlock()
	return nil
}
func (f *fakeVol) SetMute(m bool) error { f.mu.Lock(); f.muted = m; f.mu.Unlock(); return nil }
func (f *fakeVol) ToggleMute() error    { f.mu.Lock(); f.muted = !f.muted; f.mu.Unlock(); return nil }
func (f *fakeVol) level() int           { f.mu.Lock(); defer f.mu.Unlock(); return f.vol }

type fakePlayer struct {
	mu                       sync.Mutex
	kind, name, state, title string
	url                      string
	fetched                  string // letzte Adresse über PlayFetched
	plays                    int
}

func (p *fakePlayer) Info() (string, string, string, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.kind, p.name, p.state, p.title
}
func (p *fakePlayer) PlayURL(kind, name, url string) {
	p.mu.Lock()
	p.kind, p.name, p.state, p.url = kind, name, "playing", url
	p.plays++
	p.mu.Unlock()
}
func (p *fakePlayer) PlayFetched(kind, name, url string) {
	p.PlayURL(kind, name, url)
	p.mu.Lock()
	p.fetched = url
	p.mu.Unlock()
}
func (p *fakePlayer) lastFetched() string { p.mu.Lock(); defer p.mu.Unlock(); return p.fetched }
func (p *fakePlayer) PlayTone(kind, name string, _ []note, _ bool) {
	p.mu.Lock()
	p.kind, p.name, p.state, p.url = kind, name, "playing", ""
	p.plays++
	p.mu.Unlock()
}
func (p *fakePlayer) Stop() { p.mu.Lock(); p.kind, p.name, p.state = "", "", "idle"; p.mu.Unlock() }

type fakeLED struct {
	mu    sync.Mutex
	anims []string
	offs  int
}

func (l *fakeLED) Animate(n string, _ bool) { l.mu.Lock(); l.anims = append(l.anims, n); l.mu.Unlock() }
func (l *fakeLED) Off()                     { l.mu.Lock(); l.offs++; l.mu.Unlock() }

type fakeMixer struct {
	mu  sync.Mutex
	ctl map[string]int
}

func (m *fakeMixer) Get(c string) (int, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.ctl[c]
	return v, ok
}
func (m *fakeMixer) Set(c string, v int) error {
	m.mu.Lock()
	m.ctl[c] = v
	m.mu.Unlock()
	return nil
}

type testApp struct {
	*app
	vol *fakeVol
	pl  *fakePlayer
	led *fakeLED
	now time.Time
	clk sync.Mutex // at() während Goroutinen der Uhr folgen (Dienste im Test)
}

// newTestApp: afterpartyd-Kern mit Nachbildungen und einer beweglichen Uhr (Europe/Berlin).
func newTestApp(t *testing.T, start string) *testApp {
	t.Helper()
	dir := t.TempDir()
	cfg := &shellConfig{path: filepath.Join(dir, "config")}
	cfg.Set(map[string]string{"DEVICE_NAME": "Test"})
	st := loadStore(filepath.Join(dir, "afterpartyd.json"))
	st.S.Timezone = "Europe/Berlin" // Zone der Uhr im Test (die Vorgabe einer neuen Installation ist UTC)
	loc, _ := time.LoadLocation("Europe/Berlin")
	now, err := time.ParseInLocation("2006-01-02 15:04:05", start, loc)
	if err != nil {
		t.Fatal(err)
	}
	ta := &testApp{vol: &fakeVol{vol: 30}, pl: &fakePlayer{}, led: &fakeLED{}, now: now}
	a := &app{cfg: cfg, st: st}
	t.Cleanup(a.bg.Wait) // was noch im Hintergrund läuft, schriebe sonst in den nächsten Test
	a.bus = newLocalBus(a)
	a.out = newOutputMgr(a)
	a.out.confFile = func() string { return filepath.Join(t.TempDir(), "output.conf") }
	a.out.restart = func() {}
	a.clock = func() time.Time {
		ta.clk.Lock()
		defer ta.clk.Unlock()
		return ta.now
	}
	a.vol, a.pl, a.led = ta.vol, ta.pl, ta.led
	a.src = newSourceHub(a)
	a.src.procRoot = filepath.Join(dir, "proc")
	a.mix = newMixSync(&fakeMixer{ctl: map[string]int{}})
	a.ann = newAnnouncer(a, "null")
	a.sch = newScheduler(a)
	a.sch.tickFile = filepath.Join(dir, "alarm.tick")
	ta.app = a
	return ta
}

func (ta *testApp) at(s string) {
	loc, _ := time.LoadLocation("Europe/Berlin")
	ta.clk.Lock()
	ta.now, _ = time.ParseInLocation("2006-01-02 15:04:05", s, loc)
	ta.clk.Unlock()
}
