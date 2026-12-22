'use strict';
// Gemeinsames für Tests der Weboberfläche gegen den Demo-Dienst (Build-Tag "demo"; braucht go im PATH):
//   const D = require('./webui_demo.js'); const demo = await D.startDemo(); ... demo.stop();
//   D.drawPage(demo, route, { onPair, mode }) zeichnet eine Seite frisch in der Browser-Attrappe und liefert das
//   geschriebene HTML, Fehler und die Texte, die T()/tt() dabei geliefert haben.
const fs = require('fs');
const os = require('os');
const net = require('net');
const path = require('path');
const { execFileSync, spawn } = require('child_process');
const { load } = require('./webui_fake.js');

const ROOT = path.join(__dirname, '..');
const sleep = ms => new Promise(r => setTimeout(r, ms));
const freePort = () => new Promise(r => { const s = net.createServer().listen(0, '127.0.0.1', () => { const p = s.address().port; s.close(() => r(p)); }); });

// Demo-Dienst bauen und starten; liefert Adresse und stop()
async function startDemo(lang = 'en') {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'webui-demo-'));
  const bin = path.join(dir, 'afterpartyd-demo');
  execFileSync('go', ['build', '-tags', 'demo', '-o', bin, '.'], { cwd: path.join(ROOT, 'src', 'afterpartyd'), stdio: 'pipe' });
  const port = await freePort(), base = `http://127.0.0.1:${port}`;
  const demo = spawn(bin, ['-demo', path.join(ROOT, 'demo', 'world.json'), '-listen', `127.0.0.1:${port}`],
    { cwd: ROOT, env: { ...process.env, DEMO_LANG: lang }, stdio: 'ignore' });
  const stop = () => { demo.kill(); fs.rmSync(dir, { recursive: true, force: true }); };
  for (let t = 0; t < 50; t++) {
    const up = await fetch(base + '/api/status').then(r => r.ok, () => false);
    if (up) break;
    await sleep(100);
  }
  return { base, stop };
}

// Antworten für den Test ändern, ohne den Dienst zu ändern: mode stellt die Anbindung an Home Assistant um
// ("esphome" | "legacy"), edit(pfad, json) darf jede JSON-Antwort ändern
function rewrite(body, p, o) {
  if (!o.mode && !o.edit) return body;
  let j;
  try { j = JSON.parse(body); } catch (e) { return body; }
  if (o.mode && p === '/api/settings') j.settings.homeAssistant = { ...(j.settings.homeAssistant || {}), link: o.mode };
  if (o.edit) o.edit(p, j);
  return JSON.stringify(j);
}

// nur lesen; der Demo-Dienst antwortet echt. o.onJSON sieht jede Antwort, o.onRequest jeden Pfad.
const demoFetch = (base, o) => async (p, init = {}) => {
  if (o.onRequest) o.onRequest(p);
  if ((init.method || 'GET') !== 'GET') throw new TypeError('nur GET im Test');
  const r = await fetch(base + p);
  const body = rewrite(await r.text(), p, o);
  try { if (o.onJSON) o.onJSON(JSON.parse(body)); } catch (e) { /* kein JSON */ }
  return { status: r.status, ok: r.ok, statusText: String(r.status), json: async () => JSON.parse(body), text: async () => body };
};

// T() und tt() melden jedes Paar (en, de) an __pair
function counted(f, src) {
  if (f !== 'core.js') return src;
  const out = src.replace('const T = (en, de) => `', 'const T = (en, de) => __pair(en, de, "T") || `')
    .replace("const tt = (en, de) => (", "const tt = (en, de) => __pair(en, de, 'tt') || (");
  if ((out.match(/__pair/g) || []).length !== 2) throw new Error('T()/tt() in core.js nicht gefunden');
  return out;
}

// Eine Seite frisch öffnen (die Oberfläche startet direkt mit ihr); liefert, was die Seite geschrieben hat.
// opts.onPair(en, de, wo), opts.onJSON(antwort), opts.onRequest(pfad), opts.mode ("esphome" | "legacy"),
// opts.edit(pfad, json), opts.globals (zusätzlich im Kontext). Liefert auch view: das HTML des ganzen Bereichs.
let late = '';
process.on('unhandledRejection', e => { late = late || String((e && e.stack) || e); });
async function drawPage(demo, r, opts = {}) {
  const writes = new Map();
  let B = null, err = '';
  late = '';
  const pair = opts.onPair || (() => {});
  try {
    B = load({ pages: true, fetch: demoFetch(demo.base, opts), hash: '#/' + r, globals: { __pair: pair, ...opts.globals }, source: counted,
      onWrite: (e, h) => { writes.set(e, h); } });
    for (let t = 0; t < 40 && !B.run('!!S && !!CFG'); t++) await sleep(50);
    await sleep(300); // Nachladen der Seite (GET) und Zeichnen
    B.run('tick()');
  } catch (e) { err = e.message; }
  const view = B && B.els.has('#view') ? String(B.els.get('#view').innerHTML) : '';
  return { B, err: err || late, html: [...writes.values()].map(String), view, toasts: B ? B.toasts() : [] };
}

module.exports = { startDemo, drawPage, sleep, ROOT };
