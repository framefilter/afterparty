'use strict';
// Attrappe eines Browsers für Tests der Weboberfläche ohne Browser: lädt core.js, live.js und app.js in einen eigenen
// Kontext mit nachgebildetem DOM, Uhr (Zeit läuft nur mit advance()), fetch und EventSource.
//   const B = load(); await B.flush(); B.run('route') ...
const fs = require('fs');
const path = require('path');
const vm = require('vm');

const WEB = path.join(__dirname, '..', 'src', 'afterpartyd', 'web');

// Element mit den Feldern, die die Oberfläche benutzt; Kinder nur für die Hinweise (#toasts).
// onWrite(element, html) erfährt jedes Schreiben von innerHTML.
function element(sel, onWrite) {
  let inner = '';
  const e = {
    sel, textContent: '', value: '', hidden: false, dataset: {}, style: { setProperty() {} }, children: [], clientWidth: 0,
    get innerHTML() { return inner; },
    set innerHTML(h) { inner = h; if (onWrite) { onWrite(e, h); } },
    classList: { add() {}, remove() {}, toggle() {}, contains: () => false },
    addEventListener() {}, removeEventListener() {}, dispatchEvent() {}, setAttribute() {}, removeAttribute() {},
    getAttribute: () => null, click() {}, replaceChildren() {}, append() {}, querySelector: () => null,
    querySelectorAll: () => [], closest: () => null, contains: () => false,
    appendChild(c) { e.children.push(c); c.remove = () => { e.children = e.children.filter(x => x !== c); }; },
    remove() {},
  };
  return e;
}

// Uhr: setTimeout/setInterval laufen erst mit advance(ms)
function clock() {
  let now = 0, seq = 0;
  const timers = new Map();
  const add = (fn, ms, every) => { const id = ++seq; timers.set(id, { fn, at: now + (ms || 0), every }); return id; };
  const c = {
    now: () => now,
    setTimeout: (fn, ms) => add(fn, ms, 0),
    setInterval: (fn, ms) => add(fn, ms, ms || 1),
    clear: id => timers.delete(id),
    pending: () => timers.size,
    // führt fällige Zeitgeber in zeitlicher Folge aus
    advance(ms) {
      const end = now + ms;
      for (;;) {
        const due = [...timers.entries()].filter(([, t]) => t.at <= end).sort((a, b) => a[1].at - b[1].at)[0];
        if (!due) { break; }
        const [id, t] = due;
        now = t.at;
        if (t.every) { t.at += t.every; } else { timers.delete(id); }
        t.fn();
      }
      now = end;
    },
  };
  return c;
}

const STATUS = () => ({ name: 'Test', device: { link: '', model: 'Test', capabilities: [] }, timers: [], sleepSecs: 0, sys: { services: [] }, wifi: {} });
const SETTINGS = () => ({ settings: { timers: [], wifi: {} }, device: { name: 'Test', sendspinServer: '' }, groups: [], services: [] });

// load(): Oberfläche starten. net(path, init) beantwortet fetch: { status, body } oder eine Ausnahme (Netz weg);
// ohne Antwort (undefined) bleibt die Anfrage hängen.
// opts.pages: die echten Seiten laden (Reihenfolge wie index.html) statt der Testseiten; opts.fetch ersetzt fetch
// ganz (z. B. ein laufender Demo-Dienst); opts.source(datei, text) darf den geladenen Code vorher ändern; opts.globals
// kommen zusätzlich in den Kontext.
function load(opts = {}) {
  const els = new Map();
  const $el = sel => { if (!els.has(sel)) { els.set(sel, element(sel, opts.onWrite)); } return els.get(sel); };
  const ck = clock();
  const B = { reloads: 0, hanging: 0, sources: [], requests: [], clock: ck, el: $el, lang: 'en' };
  B.net = opts.net || (p => (p === '/api/settings' ? { status: 200, body: SETTINGS() } : { status: 200, body: STATUS() }));

  class FakeEventSource {
    constructor(url) { this.url = url; this.readyState = 0; this.on = {}; B.sources.push(this); }
    addEventListener(k, fn) { this.on[k] = fn; }
    close() { this.readyState = 2; }
    emit(k, data) { this.readyState = 1; this.on[k]({ data: JSON.stringify(data) }); }
    fail() { this.onerror(); }
  }
  let langObserver = null;
  class FakeObserver { constructor(fn) { this.fn = fn; } observe(target) { if (target === doc.documentElement) { langObserver = this.fn; } } takeRecords() { return []; } }

  const doc = {
    documentElement: { get lang() { return B.lang; }, fontSize: 16 },
    activeElement: null,
    querySelector: sel => $el(sel),
    querySelectorAll: () => [],
    createElement: tag => element(tag),
    addEventListener() {},
  };
  const location = { hash: opts.hash || '', reload: () => { B.reloads++; } };
  const ctx = {
    console, JSON, Math, Date: class extends Date { static now() { return ck.now(); } }, Promise, Error, Object, Array, Set, Map, WeakMap, String, Number, RegExp, Intl,
    document: doc, location, history: { replaceState() {} }, navigator: { language: 'en-US' },
    setTimeout: ck.setTimeout, setInterval: ck.setInterval, clearTimeout: ck.clear, clearInterval: ck.clear,
    requestAnimationFrame() {}, getComputedStyle: () => ({ fontSize: '16px' }), scrollTo() {},
    MutationObserver: FakeObserver, ResizeObserver: FakeObserver, EventSource: FakeEventSource,
    AbortController, Event: class { constructor(t) { this.type = t; } },
    confirm: () => (opts.confirm === undefined ? true : opts.confirm),
    addEventListener() {},
    fetch(p, init = {}) {
      B.requests.push({ path: p, method: init.method || 'GET', body: init.body });
      let a;
      try { a = B.net(p, init); } catch (e) { return Promise.reject(new TypeError('Failed to fetch')); }
      if (a === undefined) {
        // hängt, bis der Aufrufer abbricht; B.hanging zählt die offenen
        B.hanging++;
        return new Promise((_, rej) => { if (init.signal) { init.signal.addEventListener('abort', () => { B.hanging--; rej(new Error('aborted')); }); } });
      }
      return Promise.resolve({ status: a.status, ok: a.status >= 200 && a.status < 300, statusText: String(a.status), json: async () => { if (a.body === undefined) { throw new Error('no json'); } return a.body; } });
    },
  };
  Object.assign(ctx, opts.fetch ? { fetch: opts.fetch } : {}, opts.globals);
  ctx.window = ctx;
  vm.createContext(ctx);
  // Seiten der Tests: zählen, wie oft sie gezeichnet werden.
  // B.savers: Speicher-Funktionen der Seite "network" je Kennung
  B.views = 0;
  B.savers = { 'd-save': () => Promise.resolve() };
  const pages = `PAGES.overview = { view: () => { __views(); return ''; }, bind() {} };
    PAGES.network = { view: () => { __views(); return ''; }, bind() { __saverIds().forEach(id => saver(id, () => __save(id))); } }; PAGES.devices = { view: () => '', bind() {} };`;
  ctx.__views = () => { B.views++; };
  ctx.__saverIds = () => Object.keys(B.savers);
  ctx.__save = id => B.savers[id]();
  const run = f => vm.runInContext((opts.source || ((_, s) => s))(f, fs.readFileSync(path.join(WEB, f), 'utf8')), ctx, { filename: f });
  if (opts.pages) {
    const html = fs.readFileSync(path.join(WEB, 'index.html'), 'utf8');
    [...html.matchAll(/<script src="([^"]+)"/g)].map(m => m[1]).filter(f => f !== 'boot.js').forEach(run);
  } else {
    ['core.js', 'live.js'].forEach(run);
    vm.runInContext(pages, ctx);
    run('app.js');
  }

  B.run = code => vm.runInContext(code, ctx);
  B.els = els;
  B.ctx = ctx;
  B.setLang = l => { B.lang = l; if (langObserver) { langObserver([]); } };
  // Mikroaufgaben (Promises) abarbeiten
  B.flush = async () => { for (let i = 0; i < 20; i++) { await new Promise(r => setImmediate(r)); } };
  B.advance = async ms => { const step = 500; for (let t = 0; t < ms; t += step) { ck.advance(Math.min(step, ms - t)); await B.flush(); } };
  B.toasts = () => $el('#toasts').children.map(d => `${d.dataset.kind}:${d.children[0].textContent}`);
  B.es = () => B.sources[B.sources.length - 1];
  return B;
}

module.exports = { load, STATUS, SETTINGS };
