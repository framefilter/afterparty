'use strict';
// Nichts geht verloren.   node tests/webui_inventory_test.js   (braucht go im PATH)
// tests/webui_inventory.json hält fest, was die Oberfläche vor der Zusammenlegung der Seiten zu Bereichen bot:
//   controls: die Kennungen (id) aller Eingaben, Auswahlen, Schalter und Knöpfe je Anbindung (legacy | esphome),
//   help: alle Erklärtexte (T()/tt() mit mindestens 40 Zeichen) als Paare [en, de]; der englische Text ist der Schlüssel.
// Der Test zeichnet jeden Bereich in beiden Anbindungen gegen den Demo-Dienst und verlangt jede Kennung und jeden
// Erklärtext wieder (in Hinweis-Knöpfen und zugeklappten Teilen zählt er mit). Ausnahmen stehen begründet in der Datei
// ("notes"): "replaced" alte Kennung -> neue, "modeOnly" Kennung -> Anbindung, in der sie allein gilt, "reworded" alter
// Erklärtext -> neuer (dann zählt der neue), "retired" Weggefallenes mit Grund, "folded" Kennung -> Anbindung, in der sie
// unter „Andere Wege der Anbindung“ steht (genau diese und keine anderen).
//   node tests/webui_inventory_test.js --record   schreibt die Datei aus der aktuellen Oberfläche neu (nur einmal, vorher)
const fs = require('fs');
const path = require('path');
const D = require('./webui_demo.js');

const FILE = path.join(__dirname, 'webui_inventory.json');
const WEB = path.join(D.ROOT, 'src', 'afterpartyd', 'web');
const OLD_ROUTES = ['', 'radio', 'alarms', 'briefing', 'settings/sound', 'settings/output', 'settings/ring', 'settings/sounds',
  'settings/services', 'settings/maint', 'buttons', 'ha', 'network', 'devices', 'system', 'setup'];
const NEW_ROUTES = ['', 'listen', 'speaker', 'ha', 'network', 'system', 'setup'];
const MODES = ['legacy', 'esphome'];
const HELP_MIN = 40;
let fails = 0;
const ok = (cond, msg) => { console.log((cond ? 'ok     ' : 'FEHLER ') + msg); if (!cond) fails++; };

const CONTROL = /<(?:input|select|textarea|button)\b[^>]*?\sid="([^"]+)"|<div class="seg" id="([^"]+)"/g;
const idsOf = html => [...html.matchAll(CONTROL)].map(m => m[1] || m[2]);

// detailsAt: das <details>, das bei at beginnt, samt verschachtelten
function detailsAt(html, at) {
  const tag = /<details\b|<\/details>/g;
  tag.lastIndex = at;
  for (let depth = 0, m; (m = tag.exec(html));) {
    depth += m[0] === '</details>' ? -1 : 1;
    if (!depth) return html.slice(at, m.index + m[0].length);
  }
  return html.slice(at);
}

// alle Routen einer Anbindung zeichnen: Kennungen und Textpaare
async function survey(demo, routes, mode) {
  const ids = new Set(), pairs = new Map(), errs = [];
  for (const r of routes) {
    const p = await D.drawPage(demo, r, { mode, onPair: (en, de) => { if (typeof en === 'string' && en.length >= HELP_MIN) pairs.set(en, de); } });
    if (p.err) errs.push(`#/${r}: ${p.err}`);
    p.html.forEach(h => idsOf(h).forEach(id => ids.add(id)));
  }
  return { ids, pairs, errs };
}

async function record(demo) {
  const out = { controls: {}, help: [] };
  const help = new Map();
  for (const m of MODES) {
    const s = await survey(demo, OLD_ROUTES, m);
    if (s.errs.length) throw new Error(s.errs.join('\n'));
    out.controls[m] = [...s.ids].sort();
    s.pairs.forEach((d, e) => help.set(e, d));
  }
  // nur feste Texte: was mit seinen ersten 40 Zeichen so im Quelltext steht (keine Zustandszeilen mit Werten)
  const src = ['', 'pages'].flatMap(d => fs.readdirSync(path.join(WEB, d)).filter(f => f.endsWith('.js')).map(f => fs.readFileSync(path.join(WEB, d, f), 'utf8'))).join('').replace(/\\'/g, "'");
  out.help = [...help.entries()].filter(([e]) => src.includes(e.slice(0, HELP_MIN))).sort((a, b) => a[0].localeCompare(b[0]));
  const old = fs.existsSync(FILE) ? JSON.parse(fs.readFileSync(FILE, 'utf8')) : {};
  ['notes', 'replaced', 'modeOnly', 'reworded', 'retired', 'folded'].forEach(k => { out[k] = old[k] || {}; });
  fs.writeFileSync(FILE, JSON.stringify(out, null, 1) + '\n');
  console.log(`aufgezeichnet: ${out.controls.legacy.length} Kennungen, ${out.help.length} Erklärtexte`);
}

async function check(demo) {
  const inv = JSON.parse(fs.readFileSync(FILE, 'utf8'));
  const allPairs = new Map();
  for (const m of MODES) {
    const s = await survey(demo, NEW_ROUTES, m);
    ok(!s.errs.length, `${m}: alle Bereiche gezeichnet${s.errs.length ? ': ' + s.errs.join(' | ') : ''}`);
    s.pairs.forEach((d, e) => allPairs.set(e, d));
    const want = inv.controls[m].map(id => inv.replaced[id] || id).filter(id => !(id in inv.retired) && (inv.modeOnly[id] || m) === m);
    const lost = want.filter(id => !s.ids.has(id));
    ok(!lost.length, `${m}: alle ${want.length} Bedienelemente erreichbar${lost.length ? ' – fehlt: ' + lost.join(', ') : ''}`);
    const ha = (await D.drawPage(demo, 'ha', { mode: m })).view, at = ha.indexOf('id="ha-other"');
    const inside = at < 0 ? [] : idsOf(detailsAt(ha, at));
    const fold = Object.keys(inv.folded).filter(id => inv.folded[id] === m);
    const miss = fold.filter(id => !inside.includes(id)), extra = inside.filter(id => !fold.includes(id));
    ok(!miss.length && !extra.length, `${m}: unter „Andere Wege“ genau ${fold.length} Bedienelemente${miss.length ? ' – fehlt dort: ' + miss.join(', ') : ''}${extra.length ? ' – zusätzlich: ' + extra.join(', ') : ''}`);
  }
  const now = e => inv.reworded[e] || e;
  const gone = inv.help.filter(([e]) => !(e in inv.retired) && !allPairs.has(now(e)));
  ok(!gone.length, `alle ${inv.help.length} Erklärtexte vorhanden${gone.length ? ' – fehlt: ' + gone.map(([e]) => JSON.stringify(e.slice(0, 70))).join(' | ') : ''}`);
  const changed = inv.help.filter(([e, d]) => !(e in inv.reworded) && allPairs.has(e) && allPairs.get(e) !== d);
  ok(!changed.length, `deutsche Fassungen unverändert${changed.length ? ' – anders: ' + changed.map(([e]) => JSON.stringify(e.slice(0, 50))).join(' | ') : ''}`);
  const known = k => inv.help.some(([e]) => e === k) || inv.controls.legacy.includes(k) || inv.controls.esphome.includes(k);
  const stale = [inv.retired, inv.reworded, inv.replaced, inv.modeOnly, inv.folded].flatMap(Object.keys).filter(k => !known(k));
  ok(!stale.length, `Ausnahmen nennen nur Vorhandenes${stale.length ? ': ' + stale.join(', ') : ''}`);
}

(async () => {
  const demo = await D.startDemo();
  try { await (process.argv.includes('--record') ? record(demo) : check(demo)); } finally { demo.stop(); }
  process.exit(fails ? 1 : 0);
})().catch(e => { console.error(e); process.exit(1); });
