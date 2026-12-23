'use strict';
// Englische Oberfläche ohne deutsche Texte.   node tests/webui_lang_test.js   (braucht go im PATH)
// Startet den Demo-Dienst (Build-Tag "demo", englisch), lädt die echten Seiten in die Browser-Attrappe und zeichnet
// jede Seite. Sichtbarer Text (ohne lang="de"-Teile, mit title/aria-label/placeholder) darf nichts enthalten, das es
// nur auf Deutsch gibt: Texte aus T()/tt(), deren deutsche Fassung anders lautet, und Felder des Dienstes mit
// englischer Fassung daneben ("title"/"titleEn", "error"/"errorEn", auch Listen wie "log"/"logEn"). Fehlt eine Fassung (undefined), schlägt er
// ebenfalls fehl, ebenso fest eingetragenes Deutsch (Umlaute; die englischen Demodaten haben keine).
const D = require('./webui_demo.js');

let fails = 0;
const ok = (cond, msg) => { console.log((cond ? 'ok     ' : 'FEHLER ') + msg); if (!cond) fails++; };
// die sechs Bereiche, die erste Einrichtung (#/setup) und eine alte Adresse (leitet um)
const ROUTES = ['', 'listen', 'speaker', 'ha', 'network', 'system', 'setup', 'settings/sound'];

// Katalog: Textstücke (Text zwischen Tags) der deutschen und der englischen Fassungen
const pieces = s => String(s).replace(/<[^>]*>/g, '\n').split('\n').map(x => x.replace(/\s+/g, ' ').trim()).filter(x => x.length > 2);
const de = new Set(), en = new Set(), missing = [];
function pair(e, d, where) {
  if (e === undefined || d === undefined) { missing.push(`${where}(${JSON.stringify(e)}, ${JSON.stringify(d)})`); return; }
  pieces(e).forEach(x => en.add(x));
  if (e !== d) pieces(d).forEach(x => de.add(x));
}
// Felder des Dienstes: zu "x" die englische Fassung "xEn"
function walk(o) {
  if (!o || typeof o !== 'object') return;
  for (const [k, v] of Object.entries(o)) {
    const d = k.endsWith('En') ? o[k.slice(0, -2)] : undefined;
    if (typeof v === 'string' && typeof d === 'string') pair(v, d, 'Dienst.' + k);
    else if (Array.isArray(v) && Array.isArray(d)) v.forEach((x, i) => typeof x === 'string' && pair(x, d[i], 'Dienst.' + k));
    else walk(v);
  }
}

// Sichtbarer Text: Textknoten außerhalb von lang="de" und die vorgelesenen Attribute
const VOID = new Set(['input', 'br', 'img', 'hr', 'meta', 'link', 'source', 'wbr', 'col', 'area']);
function visible(html) {
  const out = [], stack = [];
  const hidden = () => stack.some(x => x);
  let i = 0;
  for (const m of html.matchAll(/<(\/?)([a-zA-Z][\w-]*)([^>]*)>/g)) {
    if (!hidden()) out.push(...pieces(html.slice(i, m.index).replace(/&nbsp;/g, ' ')));
    i = m.index + m[0].length;
    const [, close, tag, attrs] = m;
    if (close) { stack.pop(); continue; }
    if (!hidden()) for (const a of attrs.matchAll(/\b(?:title|aria-label|placeholder|alt)="([^"]*)"/g)) out.push(...pieces(a[1]));
    if (VOID.has(tag.toLowerCase()) || attrs.trim().endsWith('/')) continue;
    stack.push(/\blang="de"/.test(attrs));
  }
  if (!hidden()) out.push(...pieces(html.slice(i)));
  return out;
}

// Eine Seite frisch öffnen; sichtbarer Text aus allem, was sie geschrieben hat, und den Meldungen
async function drawPage(demo, r) {
  const p = await D.drawPage(demo, r, { onPair: pair, onJSON: walk });
  return { err: p.err, seen: p.html.flatMap(visible).concat(p.toasts.flatMap(pieces)) };
}

// englische Namen aller Gebiete (Intl), wie sie die Länderauswahl zeigt
const REGIONS = new Set((() => { const n = new Intl.DisplayNames(['en'], { type: 'region' }), A = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ', o = [];
  for (const a of A) for (const b of A) { try { o.push(n.of(a + b)); } catch (e) { /* kein Gebiet */ } } return o; })());

function checkPage(r, { err, seen }) {
  const german = [...new Set(seen.filter(x => de.has(x) && !en.has(x)))];
  // fest eingetragenes Deutsch ohne T(): Umlaute kommen in den englischen Demodaten nicht vor
  // (Ländernamen der Sendersuche kommen aus Intl in der Sprache der Oberfläche, etwa „Türkiye“: keine deutschen Texte)
  const umlaut = seen.filter(x => /[äöüÄÖÜß]/.test(x) && !REGIONS.has(x));
  const broken = seen.filter(x => /\bundefined\b|\[object Object\]/.test(x));
  const list = (l, n = 3) => (l.length ? ': ' + l.slice(0, n).join(' | ') : '');
  ok(!err, `#/${r}: gezeichnet${err ? ' – ' + err : ''}`);
  ok(seen.length > 20 && !german.length, `#/${r}: kein deutscher Text auf Englisch (${seen.length} Stücke)${list(german, 9)}`);
  ok(!umlaut.length, `#/${r}: keine Umlaute${list(umlaut)}`);
  ok(!broken.length, `#/${r}: keine fehlenden Werte${list(broken)}`);
}

(async () => {
  const demo = await D.startDemo();
  try {
    for (const r of ROUTES) checkPage(r, await drawPage(demo, r));
    checkPage('ha (ESPHome)', await (async () => { const p = await D.drawPage(demo, 'ha', { onPair: pair, onJSON: walk, mode: 'esphome' }); return { err: p.err, seen: p.html.flatMap(visible) }; })());
    ok(!missing.length, `jeder Text in beiden Sprachen${missing.length ? ': ' + [...new Set(missing)].slice(0, 5).join(' | ') : ''}`);
    ok(de.has('Bluetooth-Wiedergabe') || de.has('Weboberfläche (afterpartyd)'), 'Dienst-Titel im Katalog (Probe, dass er greift)');
  } finally { demo.stop(); }
  process.exit(fails ? 1 : 0);
})().catch(e => { console.error(e); process.exit(1); });
