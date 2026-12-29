'use strict';
// Rahmen der Weboberfläche: Zeichnen der gewählten Seite, Aktualisierung, Ereignisstrom, Navigation.
// Die Seiten selbst stehen in pages/, Gemeinsames in core.js.

// ---------------------------------------------------------------- Rahmen
// Seitenleiste: Bereiche, je zum ersten Teil (#/system allein wäre die alte Seite „Zugang & Protokolle“)
const secHref = (sec, slug) => '#/' + [sec, slug].filter(Boolean).join('/');
const secTop = sec => secHref(sec, (partsOf(sec)[0] || [])[0]);
function renderNav() {
  $('#nav').innerHTML = SECTIONS.map(([sec, ic, en, de]) => `<a class="navitem" href="${secTop(sec)}" ${sec === route ? 'aria-current="page"' : ''}>${ico(ic)}${T(en, de)}</a>`).join('');
  const s = sectionOf(route), one = s[4].length === 1 && PART_INFO[s[4][0][1]];
  $('#phead').innerHTML = `<h1>${T(s[2], s[3])}</h1>${one ? `<p>${T(...one)}</p>` : ''}`;
}
function partHTML([slug, page, en, de], many) {
  const inf = PART_INFO[page];
  return `<section class="part" id="part-${slug || page}" aria-label="${esc(tt(en, de))}">${many ? `<h2 class="part-head">${T(en, de)}${inf ? info(inf[0], inf[1], tt(en, de)) : ''}</h2>` : ''}
    <div data-part="${page}">${PAGES[page].view()}</div></section>`;
}
function subnavHTML(parts) {
  return parts.length < 2 ? '' : `<nav class="subnav" aria-label="${tt('On this page', 'Auf dieser Seite')}">${parts.map(([slug, , en, de]) => `<a href="${secHref(route, slug)}" ${partNow === slug ? 'aria-current="location"' : ''}>${T(en, de)}</a>`).join('')}</nav>`;
}
function renderAll() {
  if (!S || !CFG || route === null) return;
  const parts = partsOf(route);
  SAVERS = []; popSeen.clear();
  renderNav();
  renderRestart();
  $('#view').innerHTML = subnavHTML(parts) + parts.map(p => partHTML(p, parts.length > 1)).join('');
  parts.forEach(p => PAGES[p[1]].bind());
  showSavebar();
  renderBottomNav();
  layoutGrids();
}
// Einen Teil neu zeichnen, Eingaben in den anderen bleiben; ohne Angabe der zuletzt bediente
let partHint = '';
function render(page) {
  const p = page || partHint;
  if (!p || route === null) { renderAll(); return; }
  if (!shown(p)) { if (!page) renderAll(); return; }
  const box = $(`#view [data-part="${p}"]`);
  if (!box) { renderAll(); return; }
  $$('.pop', box).forEach(x => popSeen.delete(x.id.replace(/-\d+$/, '')));
  box.innerHTML = PAGES[p].view();
  PAGES[p].bind();
  showSavebar();
  layoutGrids();
}
['click', 'input', 'change', 'keydown'].forEach(k => $('#view').addEventListener(k, e => { const b = e.target.closest && e.target.closest('[data-part]'); partHint = b ? b.dataset.part : ''; }, true));
function tick() {
  if (!S) return;
  const link = S.device ? S.device.link : 'audio-ui';
  const conn = offline ? T(...STATES.reconnecting) : !link ? esc(S.device.model || '') : S.wamp ? T('connected', 'verbunden') : T(`${link} not reachable`, `${link} nicht erreichbar`);
  const cst = offline ? 'wait' : !link || S.wamp ? 'ok' : 'bad';
  ['#conn', '#conn-m'].forEach(id => { const c = $(id); patch(c, conn); c.dataset.state = cst; });
  $('#brand').textContent = S.name; $('#brand-m').textContent = S.name;
  document.title = S.name;
  if (route === null) return;
  popSeen.clear();
  partsOf(route).forEach(p => { if (PAGES[p[1]].tick) PAGES[p[1]].tick(); });
}
const cfgSigOf = c => JSON.stringify({ ...c, settings: { ...c.settings, timers: 0 } });
const inFormFocus = () => { const e = document.activeElement; return !!e && $('#view').contains(e) && ['INPUT', 'SELECT', 'TEXTAREA'].includes(e.tagName); };
async function loadCfg() { CFG = await api('/api/settings'); cfgSig = cfgSigOf(CFG); dirty = false; }
// Einstellungen, die sich von außen ändern (zweiter Browser, Home Assistant, Datei), live nachführen,
// solange der Nutzer in der Ansicht nichts eingegeben hat
async function pollCfg() {
  const c = await api('/api/settings'), sig = cfgSigOf(c);
  if (sig === cfgSig) return;
  if (route !== '' && (editing() || inFormFocus())) return; // später erneut versuchen
  cfgSig = sig; CFG = c;
  if (route !== '') { draft = {}; renderAll(); }
}
$('#view').addEventListener('input', e => { if (e.target.id !== 'vol' && e.target.id !== 'vol2') { dirty = true; markDirty(e.target); } });
$('#view').addEventListener('change', e => { if (e.target.id !== 'vol' && e.target.id !== 'vol2') { dirty = true; markDirty(e.target); } });
$('#view').addEventListener('click', e => { const t = e.target.closest('.switch, .seg button, .a-day, .chip[data-set], [data-del], [data-adel], [data-bdel], #r-add, #a-add, #b-add, [data-bdel2], [data-bmv], #bi-add, [data-mv], #rq-add, [data-rbdel], [data-rsadd], [data-geo], .ring-pick [data-led]'); if (t) markDirty(t); }, true);
// gefüllte Spur der Schieberegler folgt dem Ziehen (nur bei Eingaben, keine Schleife)
document.addEventListener('input', e => { if (e.target.type === 'range') fillRange(e.target); });
$('#sb-save').onclick = saveAll;
$('#sb-discard').onclick = discardAll;
async function refresh(waitMs) { S = await api('/api/status', 'GET', undefined, waitMs); tick(); }
// Live-Zustand über Server-Sent Events (/api/events): Status bei jeder Änderung und alle 10 s, "settings" bei geänderten
// Einstellungen. Timer und Schlummertimer zählt die Seite selbst herunter.
// Reißt der Strom ab oder bleibt er stumm (WLAN-Ausfall: dann meldet der Browser oft gar keinen Fehler), zeigt die
// Kopfzeile „verbindet neu“, die Seite fragt alle 5 s ab und baut den Strom nach 8 s neu auf. Ansicht, Eingaben und
// Entwürfe bleiben stehen; verpasste Einstellungen holt sie nach, sobald der Strom wieder da ist.
//   Strom ──Fehler/stumm──> lost(): Kopfzeile, Abfrage, ein Neuversuch ──> connectEvents() ──erster Status──> online()
const POLL_MS = 5000, RETRY_MS = 8000, QUIET_MS = 25000, NET_WAIT_MS = 8000;
let es = null, pollTimer = null, retryTimer = null, lastEvent = 0, offline = false, loginWarned = false;
const poll = () => refresh(NET_WAIT_MS).catch(() => {});
function connectEvents() {
  retryTimer = null;
  if (!window.EventSource) { pollTimer = pollTimer || setInterval(poll, POLL_MS); return; }
  const src = es = new EventSource('/api/events');
  lastEvent = Date.now();
  src.addEventListener('status', ev => { lastEvent = Date.now(); S = JSON.parse(ev.data); online(); tick(); });
  src.addEventListener('settings', () => { lastEvent = Date.now(); pollCfg().catch(() => {}); });
  src.onerror = () => lost(src);
}
// Strom verloren; ein schon ersetzter Strom zählt nicht mehr (mehrere Fehlermeldungen hintereinander)
function lost(src) {
  if (src !== es) return;
  src.close(); es = null; offline = true; tick();
  checkSession();
  if (!pollTimer) pollTimer = setInterval(poll, POLL_MS);
  if (!retryTimer) retryTimer = setTimeout(connectEvents, RETRY_MS);
}
function online() {
  if (pollTimer) { clearInterval(pollTimer); pollTimer = null; }
  if (!offline) return;
  offline = false; loginWarned = false;
  pollCfg().catch(() => {}); // "settings"-Meldungen während des Ausfalls
}
// Lag es an der Sitzung? Mit Ungespeichertem einmal ein Hinweis statt Neuladen (signedOut in core.js)
function checkSession() {
  api('/api/status', 'GET', undefined, NET_WAIT_MS).catch(e => {
    if (e.signedOut && !loginWarned) { loginWarned = true; toast(e.message, 'error', { label: tt('Sign in', 'Anmelden'), fn: () => location.reload() }); }
  });
}
setInterval(() => { if (es && Date.now() - lastEvent > QUIET_MS) lost(es); }, POLL_MS);
setInterval(() => {
  if (!S) return;
  let ch = false;
  S.timers.forEach(t => { if (t.remaining > 0) { t.remaining--; ch = true; } });
  if (S.sleepSecs > 1) { S.sleepSecs--; ch = true; }
  if (ch) tick();
}, 1000);
let startFailed = false;
async function start() {
  try { await loadCfg(); await refresh(); } catch (e) { // e.g. while the speaker restarts: say it once, keep trying
    if (!startFailed) toast(friendly(e.message), 'error');
    startFailed = true;
    if (!e.signedOut) setTimeout(start, RETRY_MS);
    return;
  }
  route = null; // nothing drawn yet, whatever the address did meanwhile
  onHash(); connectEvents();
}
// #/<bereich>/<teil>; alte Adressen (#/alarms) werden ersetzt. Im selben Bereich nur springen.
let lastHash = location.hash, partNow = '';
function onHash() {
  const want = location.hash, r = resolveRoute(want);
  if (r.to !== undefined) history.replaceState(null, '', secHref(...r.to.split('/')));
  if (r.sec === route && !r.setup) { partNow = r.slug; renderSubnav(); toPart(); lastHash = location.hash; return; }
  if (unsaved() && r.sec !== route) {
    history.replaceState(null, '', lastHash || '#/');
    ask(tt('There are unsaved changes on this page. Leave without saving them?', 'Auf dieser Seite gibt es ungespeicherte Änderungen. Ohne Speichern verlassen?'), tt('Leave without saving', 'Ohne Speichern verlassen'), true)
      .then(y => { if (y) { dirtySavers.clear(); dirty = false; location.hash = want; } });
    return;
  }
  if (r.setup) firstRunOpen(true);
  lastHash = location.hash;
  dropUndo(); dirtySavers.clear();
  Object.values(PAGES).forEach(p => p.leave && p.leave(r.sec));
  route = r.sec; partNow = r.slug; partHint = ''; draft = {}; dirty = false; renderAll();
  toPart();
}
function renderSubnav() { const n = $('#view .subnav'); if (n) n.outerHTML = subnavHTML(partsOf(route)); }
function toPart() {
  const el = partNow && $('#part-' + partNow);
  if (el && el.scrollIntoView) el.scrollIntoView({ block: 'start' }); else window.scrollTo(0, 0);
}
// Handy: Leiste unten; „Menü“ öffnet alle Bereiche (#side) als Blatt
const NAV_MAIN = SECTIONS.slice(0, 3);
function renderBottomNav() {
  const inMain = NAV_MAIN.some(n => n[0] === route);
  $('#bnav').innerHTML = NAV_MAIN.map(([r, ic, en, de]) => `<a href="${secTop(r)}" ${route === r ? 'aria-current="page"' : ''}>${ico(ic)}${T(en, de)}</a>`).join('')
    + `<button type="button" id="menu-btn" aria-controls="side" aria-expanded="${menuOpen()}" ${inMain ? '' : 'aria-current="page"'}>${ico('menu')}${T('Menu', 'Menü')}</button>`;
  $('#menu-btn').onclick = () => menu(true);
}
// Blatt öffnen/schließen; Esc, Tippen daneben oder eine Seite wählen schließt es, der Fokus kehrt zum Knopf zurück
const menuOpen = () => !!document.body && document.body.classList.contains('menu-open');
function menu(open) {
  document.body.classList.toggle('menu-open', open);
  $('#scrim').hidden = !open;
  // while open, the sheet is a dialog: the page behind it is out of reach
  const side = $('#side');
  if (open) { side.setAttribute('role', 'dialog'); side.setAttribute('aria-modal', 'true'); side.setAttribute('aria-label', tt('Menu', 'Menü')); } else ['role', 'aria-modal', 'aria-label'].forEach(a => side.removeAttribute(a));
  $('.main').inert = open;
  const b = $('#menu-btn'); if (b) b.setAttribute('aria-expanded', open);
  if (open) { const a = $('#side [aria-current="page"]') || $('#side a'); if (a) a.focus(); } else if (b && $('#side').contains(document.activeElement)) b.focus();
}
$('#scrim').addEventListener('click', () => menu(false));
// wide enough for the side bar (app.css): the sheet is gone, so the page must not stay locked behind it
if (window.matchMedia) matchMedia('(min-width:900px)').addEventListener('change', e => { if (e.matches && menuOpen()) menu(false); });
$('#side').addEventListener('click', e => { if (e.target.closest('a')) menu(false); });
document.addEventListener('keydown', e => { if (e.key === 'Escape' && menuOpen()) menu(false); });
window.addEventListener('hashchange', onHash);
// Sprache gewechselt: neu zeichnen, aber nicht über ungespeicherte Eingaben hinweg (Texte folgen nach dem Speichern)
new MutationObserver(() => { if (!editing()) renderAll(); }).observe(document.documentElement, { attributes: true, attributeFilter: ['lang'] });
// Kachel-Seiten: jede Kachel in die jeweils kürzeste Spalte. CSS-Spalten balancieren nur die Höhen und lassen eine Spalte
// leer, sobald eine Kachel so hoch ist wie die übrigen zusammen (Briefing, Einstellungen). Spaltenzahl nach Breite (je 300 px).
let laying = false, laidWidth = 0;
function layoutGrids() {
  const view = $('#view'); if (!view) return;
  laying = true;
  laidWidth = view.clientWidth;
  const gap = 1.2 * parseFloat(getComputedStyle(document.documentElement).fontSize);
  $$('.grid:not(.kpis)', view).forEach(g => {
    const fit = Math.max(1, Math.floor((g.clientWidth + gap) / (300 + gap)));
    const items = [];
    [...g.children].forEach(c => c.classList.contains('mrow') ? c.querySelectorAll(':scope > .mcol > *').forEach(x => items.push(x)) : items.push(c));
    const n = Math.min(fit, items.filter(x => !x.classList.contains('wide-card')).length || 1); // nie mehr Spalten als Kacheln
    items.forEach((x, i) => { if (x.dataset.mi === undefined) x.dataset.mi = i; });
    items.sort((a, b) => a.dataset.mi - b.dataset.mi);
    g.replaceChildren();
    g.classList.toggle('mason', n > 1);
    if (n === 1) { g.append(...items); return; }
    let cols = null;
    items.forEach(x => {
      if (x.classList.contains('wide-card')) { cols = null; g.append(x); return; }
      if (!cols) {
        const row = document.createElement('div'); row.className = 'mrow';
        cols = Array.from({ length: n }, () => { const c = document.createElement('div'); c.className = 'mcol'; row.append(c); return c; });
        g.append(row);
      }
      cols.reduce((a, b) => b.offsetHeight < a.offsetHeight ? b : a).append(x);
    });
  });
  laying = false;
}
const gridObs = new MutationObserver(recs => { if (laying || !layoutNeeded(recs, $('#view'))) return; layoutGrids(); gridObs.takeRecords(); });
if ($('#view')) {
  gridObs.observe($('#view'), { childList: true, subtree: true });
  new ResizeObserver(() => { if ($('#view').clientWidth !== laidWidth) requestAnimationFrame(layoutGrids); }).observe($('#view'));
}
start();
