'use strict';
// Bereiche der Weboberfläche.   node tests/webui_sections_test.js   (braucht go im PATH)
// - Alte Adressen (#/alarms, #/settings/sound …) führen zum richtigen Bereich und Teil und ersetzen die Adresse.
// - Anbindung: Mit ESPHome stehen Wyoming, API-Schlüssel und MQTT unter „Andere Wege der Anbindung“ (zugeklappt), dazu
//   der Hinweis „In Home Assistant verwaltet“; mit der Afterparty-Integration ist beides nicht da und alles offen.
// - Auswahllisten aus Home Assistant (/api/ha/options) nur mit Adresse und hinterlegtem Token (tokenSet).
// - Hinweis-Knöpfe: jeder zeigt auf sein popover (popovertarget, aria-controls, aria-describedby) und hat einen Namen;
//   keine Kennung doppelt in einem Bereich.
// - Zu alter Browser: boot.js nennt, was fehlt, und zeigt einen ruhigen Hinweis.
const fs = require('fs');
const path = require('path');
const vm = require('vm');
const D = require('./webui_demo.js');

let fails = 0;
const ok = (cond, msg) => { console.log((cond ? 'ok     ' : 'FEHLER ') + msg); if (!cond) fails++; };
const SECTIONS = ['', 'listen', 'speaker', 'ha', 'network', 'system'];

const REDIRECTS = {
  radio: 'listen/radio', alarms: 'listen/alarms', briefing: 'listen/briefing', settings: 'speaker/sound', 'settings/sound': 'speaker/sound',
  'settings/sounds': 'speaker/sounds', 'settings/ring': 'speaker/ring', buttons: 'speaker/buttons', 'settings/output': 'speaker/output',
  network: 'network/wifi', devices: 'network/speakers', 'settings/services': 'system/services', 'settings/maint': 'system/maint',
  system: 'system/access', setup: '',
};
async function redirects(demo) {
  for (const [old, want] of Object.entries(REDIRECTS)) {
    const replaced = [];
    const p = await D.drawPage(demo, old, { globals: { history: { replaceState: (a, b, u) => replaced.push(u) } } });
    const [sec, slug = ''] = want.split('/');
    const at = p.B.run('[route, partNow]');
    const part = !slug || p.view.includes(`id="part-${slug}"`);
    ok(!p.err && at[0] === sec && at[1] === slug && part && replaced[0] === '#/' + want, `#/${old} -> #/${want}${p.err ? ' – ' + p.err : ''} (${at}, ${replaced[0]})`);
  }
  const fr = await D.drawPage(demo, 'setup');
  ok(fr.view.includes('id="c-fr"') && fr.view.includes('id="fr-next"'), '#/setup öffnet die erste Einrichtung auf Start');
  const maint = await D.drawPage(demo, 'system/maint');
  ok(/<a [^>]*id="fr-open" href="#\/setup"/.test(maint.view), 'System > Sicherung & Update öffnet sie wieder (#/setup)');
  const unknown = await D.drawPage(demo, 'gibtsnicht');
  ok(unknown.B.run('route') === '', 'unbekannte Adresse: Start');
}

// Lage im HTML: Kennung steht innerhalb von <details id="ha-other">?
const inOther = (html, id) => { const a = html.indexOf('id="ha-other"'), b = html.indexOf(`id="${id}"`); return a >= 0 && b > a && b < html.indexOf('</details>', html.lastIndexOf('id="m-save"')) + 10; };
async function modes(demo) {
  const esp = (await D.drawPage(demo, 'ha', { mode: 'esphome' })).view, leg = (await D.drawPage(demo, 'ha', { mode: 'legacy' })).view;
  ok(/<details class="more other" id="ha-other">/.test(esp) && !/id="ha-other" open/.test(esp), 'ESPHome: „Andere Wege der Anbindung“ zugeklappt');
  // was mit ESPHome nicht gilt (voice.go: Wyoming-Port, Zuhören wird „Wort auf dem Lautsprecher“, Plätze wählt Home Assistant)
  for (const id of ['tk-add', 'vo-port', 'vo-mode', 'm-save', 'm-host', 'vo-ww']) ok(inOther(esp, id), `ESPHome: ${id} unter „Andere Wege“`);
  // was gilt: Mikrofon, Stumm, Bereich (SuggestedArea), Absenken, erlaubte Adresse (auch für die ESPHome-API), Zuhören auf Knopfdruck
  for (const id of ['vo-en', 'vo-mute', 'vo-mic', 'vo-area', 'vo-duck', 'vo-allow', 'vo-allow-ha', 'mic-chk', 'vo-listen', 'ha-url', 'ha-tts', 'ww-up', 'link-save', 'esp-show']) ok(esp.includes(`id="${id}"`) && !inOther(esp, id), `ESPHome: ${id} offen sichtbar`);
  ok(esp.includes('id="ha-managed"') && /Managed in Home Assistant/.test(esp), 'ESPHome: Hinweis „In Home Assistant verwaltet“');
  ok(!leg.includes('id="ha-other"') && !leg.includes('id="ha-managed"'), 'Afterparty-Integration: keine Klappe, kein Hinweis');
  for (const id of ['tk-add', 'vo-port', 'm-save', 'vo-ww', 'link-save']) ok(leg.includes(`id="${id}"`), `Afterparty-Integration: ${id} sichtbar`);
  ok(!leg.includes('id="esp-show"'), 'Afterparty-Integration: kein ESPHome-Schlüssel');
  ok(leg.includes('id="vo-mode"') && !inOther(leg, 'vo-mode'), 'Afterparty-Integration: Zuhören sichtbar');
  ok(/id="vo-allow-ha" aria-label="Look up Home Assistant's address">/.test(esp), '„Ermitteln“: Name sagt, was ermittelt wird');
  ok(/Used in every connection mode/.test(esp) && /Used in every connection mode/.test(leg), 'Home Assistant für den Lautsprecher: gilt in jeder Anbindung');
  // ESPHome gewählt, API läuft nicht: als Problem mit dem Grund, nicht als bloßer Text
  const off = (await D.drawPage(demo, 'ha', { mode: 'esphome', edit: (p, j) => { if (p === '/api/status') j.esphome = { on: false, error: 'x', errorEn: 'ESPHome needs Home Assistant\'s address' }; } })).view;
  ok(/class="callout callout-warn"><b><span lang="en">ESPHome API is not running<\/span>.*?<\/b>: ESPHome needs Home Assistant/.test(off), 'ESPHome aus: Warnung mit Grund');
  const on = (await D.drawPage(demo, 'ha', { mode: 'esphome', edit: (p, j) => { if (p === '/api/status') j.esphome = { on: true, connected: true }; } })).view;
  ok(!/ESPHome API is not running/.test(on) && /ESPHome: Home Assistant connected/.test(on), 'ESPHome verbunden: keine Warnung');
  // Wechsel der Anbindung: der Knopf speichert über PUT /api/settings/haLink
  const src = fs.readFileSync(path.join(D.ROOT, 'src/afterpartyd/web/pages/ha.js'), 'utf8');
  ok(/saver\('link-save'[^;]*api\('\/api\/settings\/haLink', 'PUT', \{ link: segVal\('ha-link'\) \}\)/.test(src), 'Anbindung wechseln: speichert haLink aus der Auswahl');
}

async function haOptions(demo) {
  for (const tokenSet of [false, true]) {
    const asked = [];
    await D.drawPage(demo, 'ha', { onRequest: p => asked.push(p), edit: (p, j) => { if (p === '/api/settings') j.settings.homeAssistant = { url: 'http://192.0.2.5:8123', ...(tokenSet ? { tokenSet } : {}) }; } });
    const n = asked.filter(p => p.startsWith('/api/ha/options')).length;
    ok(tokenSet ? n === 1 : n === 0, `Adresse ${tokenSet ? 'mit' : 'ohne'} Token: Auswahllisten ${tokenSet ? 'einmal' : 'nicht'} abgefragt (${n})`);
  }
}

async function popovers(demo) {
  for (const mode of ['legacy', 'esphome']) {
    for (const r of SECTIONS.concat('setup')) {
      const html = (await D.drawPage(demo, r, { mode })).view, bad = [];
      const btns = [...html.matchAll(/<button class="info"([^>]*)>/g)].map(m => m[1]);
      for (const a of btns) {
        const t = (a.match(/popovertarget="([^"]+)"/) || [])[1];
        const fine = t && a.includes(`aria-controls="${t}"`) && a.includes(`aria-describedby="${t}"`) && /aria-label="[^"]{3,}"/.test(a)
          && new RegExp(`<span class="pop" id="${t}" popover>[^<]{3,}`).test(html);
        if (!fine) bad.push(a);
      }
      const ids = [...html.matchAll(/\sid="([^"]+)"/g)].map(m => m[1]), dup = [...new Set(ids.filter((x, i) => ids.indexOf(x) !== i))];
      ok((btns.length > 0 || r === '' || r === 'setup') && !bad.length, `#/${r} (${mode}): ${btns.length} Hinweis-Knöpfe mit popover${bad.length ? ' – falsch: ' + bad.slice(0, 2).join(' | ') : ''}`);
      ok(!dup.length, `#/${r} (${mode}): keine Kennung doppelt${dup.length ? ': ' + dup.join(', ') : ''}`);
    }
  }
}

// boot.js im eigenen Kontext: fehlende Fähigkeit -> Name und Hinweis oben auf der Seite
function oldBrowser() {
  const listeners = {}, inserted = [];
  const doc = { documentElement: {}, addEventListener: (k, f) => { (listeners[k] = listeners[k] || []).push(f); }, querySelectorAll: () => [], body: { insertAdjacentHTML: (at, h) => inserted.push(at + ' ' + h) } };
  const full = () => ({ CSS: { supports: () => true }, fetch() {}, ResizeObserver() {}, Element: { prototype: { replaceChildren() {} } }, HTMLDialogElement: { prototype: { showModal() {} } } });
  const run = w => {
    const ctx = { window: w, document: doc, navigator: { language: 'en' }, localStorage: { getItem: () => null } };
    vm.createContext(ctx); vm.runInContext(fs.readFileSync(path.join(D.ROOT, 'src/afterpartyd/web/boot.js'), 'utf8').replace('})(window);', '})(window);'), ctx);
    (listeners.DOMContentLoaded || []).forEach(f => f()); listeners.DOMContentLoaded = [];
    return w;
  };
  const w = run(full());
  ok(w.lfMissing(full()).length === 0 && inserted.length === 0, 'aktueller Browser: kein Hinweis');
  const old = full(); delete old.Element.prototype.replaceChildren;
  run(old);
  const b = inserted[0] || '';
  ok(b.startsWith('afterbegin <div class="oldbrowser" role="status" data-missing="replaceChildren">'), 'ohne replaceChildren: Hinweis oben, nennt es');
  ok(/<span lang="en">This browser is too old for the speaker's page; some things may not work\. Try a current browser\.<\/span>/.test(b) && /<span lang="de">[^<]*zu alt/.test(b), 'Hinweis auf Englisch und Deutsch');
  const noVars = full(); noVars.CSS = { supports: () => false };
  ok(w.lfMissing(noVars).join() === 'CSS variables', 'ohne CSS-Variablen: genannt');
}

(async () => {
  oldBrowser();
  const demo = await D.startDemo();
  try {
    await redirects(demo);
    await modes(demo);
    await haOptions(demo);
    await popovers(demo);
  } finally { demo.stop(); }
  process.exit(fails ? 1 : 0);
})().catch(e => { console.error(e); process.exit(1); });
