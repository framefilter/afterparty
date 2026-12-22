'use strict';
// Laufende Aktualisierung ohne Flackern: Statusmeldungen kommen bei jeder Änderung, alle 10 s und während eines Timers
// jede Sekunde. patch() schreibt einen Bereich nur, wenn sich sein Inhalt geändert hat (sonst gingen Fokus, offene
// Hilfen und ein gerade gedrückter Knopf verloren); layoutNeeded() sagt, ob die Kacheln neu verteilt werden müssen
// (nur wenn Kacheln dazukommen oder wegfallen, nicht wenn sich der Inhalt einer Kachel ändert).
const liveLast = new WeakMap();
function patch(el, html) {
  if (!el || liveLast.get(el) === html) return false;
  liveLast.set(el, html);
  el.innerHTML = html;
  return true;
}
const isLayoutGrid = n => !!n.classList && n.classList.contains('grid') && !n.classList.contains('kpis');
function layoutNeeded(records, view) {
  return records.some(r => r.target === view || isLayoutGrid(r.target));
}
if (typeof module !== 'undefined') module.exports = { patch, layoutNeeded };
