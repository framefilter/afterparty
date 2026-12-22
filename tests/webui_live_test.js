'use strict';
// Laufende Aktualisierung der Weboberfläche (src/afterpartyd/web/live.js): Statusmeldungen kommen bei jeder Änderung,
// alle 10 s und während eines Timers jede Sekunde. Gezeichnet wird nur, was sich geändert hat, und die Kacheln werden
// nur neu verteilt, wenn Kacheln dazukommen oder wegfallen.   node tests/webui_live_test.js
const fs = require('fs');
const path = require('path');
const L = require('../src/afterpartyd/web/live.js');

let fails = 0;
const ok = (cond, msg) => { console.log((cond ? 'ok     ' : 'FEHLER ') + msg); if (!cond) fails++; };

// Element-Attrappe, die Schreibzugriffe zählt
const el = () => { const e = { writes: 0, html: '' }; Object.defineProperty(e, 'innerHTML', { get: () => e.html, set: v => { e.html = v; e.writes++; } }); return e; };
const a = el();
ok(L.patch(a, '<p>1</p>') === true && a.writes === 1, 'erster Stand wird geschrieben');
ok(L.patch(a, '<p>1</p>') === false && a.writes === 1, 'gleicher Stand: nichts angefasst');
ok(L.patch(a, '<p>2</p>') === true && a.writes === 2, 'geänderter Stand wird geschrieben');
ok(L.patch(null, 'x') === false, 'fehlendes Element: kein Fehler');

const view = { classList: { contains: () => false } };
const grid = { classList: { contains: c => c === 'grid' } };
const card = { classList: { contains: c => c === 'card' } };
const kpis = { classList: { contains: c => c === 'grid' || c === 'kpis' } };
ok(L.layoutNeeded([{ target: view }], view), 'neue Seite: Kacheln verteilen');
ok(L.layoutNeeded([{ target: grid }], view), 'Kachel dazu/weg: verteilen');
ok(!L.layoutNeeded([{ target: card }, { target: {} }], view), 'Inhalt einer Kachel geändert: nicht verteilen');
ok(!L.layoutNeeded([{ target: kpis }], view), 'Kennzahlen geändert: nicht verteilen');

// Jede tick-Funktion zeichnet über patch(), nie direkt über innerHTML (sonst wird jede Sekunde alles neu gesetzt)
const dir = path.join(__dirname, '..', 'src', 'afterpartyd', 'web', 'pages');
for (const f of fs.readdirSync(dir)) {
  const src = fs.readFileSync(path.join(dir, f), 'utf8');
  for (const m of src.matchAll(/^function (tick\w*)\(\) \{\n([\s\S]*?)^\}/gm)) {
    ok(!/innerHTML\s*=|render\(\)/.test(m[2]), `${f}: ${m[1]} zeichnet nur Geändertes`);
  }
}
process.exit(fails ? 1 : 0);
