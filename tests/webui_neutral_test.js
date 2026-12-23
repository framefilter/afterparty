'use strict';
// Keine regionalen Vorgaben in der Oberfläche.   node tests/webui_neutral_test.js   (braucht go im PATH)
// - Sendersuche: alle Länder zur Auswahl, keines vorgewählt (auch nicht nach Sprache oder Region des Browsers).
// - Englische Oberfläche: kein deutsches Beispiel (Domain unter HTTPS).
// - Briefing: Temperatur in °C oder °F; die Ortswahl schlägt °F für Länder mit Fahrenheit vor. Gesprochene Uhrzeit
//   in 12 oder 24 Stunden, ohne Wahl nach Sprache.
const D = require('./webui_demo.js');

let fails = 0;
const ok = (cond, msg) => { console.log((cond ? 'ok     ' : 'FEHLER ') + msg); if (!cond) fails++; };

async function radioCountries(demo) {
  for (const language of ['en-US', 'de-DE', 'de']) {
    const p = await D.drawPage(demo, 'listen/radio', { globals: { navigator: { language } } });
    const sel = (p.view.match(/<select class="select" id="rs-c"[^>]*>([\s\S]*?)<\/select>/) || [])[1] || '';
    const opts = [...sel.matchAll(/<option value="([^"]*)"/g)].map(m => m[1]);
    ok(!p.err && opts[0] === '' && opts.length > 240, `${language}: Sendersuche bietet alle Länder (${opts.length - 1})${p.err ? ' – ' + p.err : ''}`);
    ok(!/selected/.test(sel), `${language}: kein Land vorgewählt`);
  }
}

async function englishExamples(demo) {
  const p = await D.drawPage(demo, 'system/access');
  ok(!p.err && /id="hs-domain"[^>]*placeholder="speaker\.example\.com"/.test(p.view), 'HTTPS: englisches Beispiel für die Domain');
  ok(!/\.example\.de/.test(p.view), 'System: kein deutsches Beispiel in der englischen Oberfläche');
}

async function weatherUnits(demo) {
  const p = await D.drawPage(demo, 'listen/briefing');
  ok(!p.err && /id="bi-units"/.test(p.view) && /data-v="metric"[^>]*aria-pressed="true"|aria-pressed="true"[^>]*data-v="metric"/.test(p.view.slice(p.view.indexOf('id="bi-units"'))), 'Briefing: °C/°F-Wahl, °C ohne Angabe');
  const clock = p.view.slice(p.view.indexOf('id="bi-clock"'));
  ok(p.view.includes('id="bi-clock"') && /data-v="" aria-pressed="true"/.test(clock) && /data-v="12"/.test(clock) && /data-v="24"/.test(clock), 'Briefing: 12/24 Stunden, ohne Wahl nach Sprache');
  ok(p.B.run("[unitsFor('US'), unitsFor('LR'), unitsFor('DE'), unitsFor('IN'), unitsFor(undefined)].join()") === 'imperial,imperial,metric,metric,metric', 'Ortswahl: °F nur für Länder mit Fahrenheit');
}

(async () => {
  const demo = await D.startDemo();
  try {
    await radioCountries(demo);
    await englishExamples(demo);
    await weatherUnits(demo);
  } finally { demo.stop(); }
  process.exit(fails ? 1 : 0);
})().catch(e => { console.error(e); process.exit(1); });
