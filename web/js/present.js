// Presenting: one page at a time over the whole screen.
import { h, s, icon, api } from './util.js';
import { app, assetURL } from './app.js';
import { draw } from './annots.js';
import { userMatrix } from './geom.js';
import { goTo } from './view.js';
import { keyOf, read } from './keys.js';

let box, sheet, count, at = 0, idle, wheel = 0, before;
export const presenting = () => !!box;

const src = (i) => {
  const t = app.tab, p = t.v.pages[i], f = Math.min(innerWidth / p.w, innerHeight / p.h) * Math.min(devicePixelRatio || 1, 2.5);
  return `/api/doc/${t.id}/page/${i}/image?w=${Math.min(Math.max(64, Math.ceil((p.w * f) / 64) * 64), 4200)}&rev=${t.v.rev}`;
};
// A sheet is the page's picture with the marks that are not saved into it yet.
// Notes are for the author, so they stay out.
function page(i) {
  const t = app.tab, p = t.v.pages[i], m = userMatrix(p), layer = (st) => s('svg', { viewBox: `0 0 ${p.w} ${p.h}`, style: st }, s('g', { transform: m }));
  const low = layer('mix-blend-mode:multiply'), hi = layer('');
  for (const a of t.annots) {
    if (a.page !== i || a.type === 'note') continue;
    const g = draw(a, assetURL);
    g.style.mixBlendMode = '';
    (a.type === 'highlight' || a.type === 'marker' ? low : hi).firstChild.append(g);
  }
  return h('div', { class: 'sheet', 'data-page': i, style: `aspect-ratio:${p.w}/${p.h};--r:${p.w / p.h}` }, h('img', { alt: `Page ${i + 1}`, draggable: 'false', src: src(i) }), low, hi);
}
let ahead = [];
function turn(i) {
  const n = app.tab.v.pages.length;
  i = Math.max(0, Math.min(n - 1, i));
  if (sheet && i === at) return wake();
  at = i;
  const next = page(i), img = next.querySelector('img'), old = sheet;
  sheet = next;
  // The old page stays until the new one can be drawn, so nothing flashes.
  const swap = () => { if (sheet === next && box) { for (const x of box.querySelectorAll('.sheet')) x.remove(); box.prepend(next); } };
  if (old) img.decode().then(swap, swap); else swap();
  count.textContent = `${i + 1} of ${n}`;
  ahead = [i + 1, i - 1].filter((k) => k >= 0 && k < n).map((k) => { const x = new Image(); x.src = src(k); return x; });
}
function wake() {
  if (!box) return;
  box.classList.add('awake');
  clearTimeout(idle);
  idle = setTimeout(() => box?.classList.remove('awake'), 2200);
}
const refit = () => { if (!box) return; const i = at; at = -1; turn(i); };

function keys(e) {
  if (document.querySelector('dialog[open]')) return;
  const c = read(e);
  if (e.key === 'Tab') { wake(); e.stopImmediatePropagation(); return; }
  if ((e.key === 'Enter' || e.key === ' ') && e.target.closest?.('.showBar button')) { e.stopImmediatePropagation(); return; }
  e.preventDefault(); e.stopImmediatePropagation();
  if (c === 'escape' || c === 'f11' || (c && c === keyOf('present'))) return e.repeat ? null : stop();
  if (['ArrowRight', 'ArrowDown', 'PageDown', ' ', 'Enter'].includes(e.key)) return turn(at + (e.shiftKey && e.key === ' ' ? -1 : 1));
  if (['ArrowLeft', 'ArrowUp', 'PageUp', 'Backspace'].includes(e.key)) return turn(at - 1);
  if (e.key === 'Home') return turn(0);
  if (e.key === 'End') return turn(1e9);
}
const left = () => { if (!document.fullscreenElement) stop(); };

function fill(on) {
  if (app.start.fullScreen) return api('fullscreen', { on }, { method: 'POST' }).catch(() => {});
  if (on) document.documentElement.requestFullscreen?.().then(() => box && document.addEventListener('fullscreenchange', left), () => {});
  else { document.removeEventListener('fullscreenchange', left); if (document.fullscreenElement) document.exitFullscreen().catch(() => {}); }
}

export function present() {
  if (box) return stop();
  const b = (ic, l, run) => h('button', { type: 'button', title: l, 'aria-label': l, onclick: (e) => { e.stopPropagation(); run(); } }, icon(ic));
  before = document.activeElement;
  count = h('span', { 'aria-live': 'polite' });
  box = h('div', { id: 'show', tabindex: '-1', role: 'region', 'aria-label': 'Presentation' },
    h('div', { class: 'showBar', onclick: (e) => e.stopPropagation() }, b('chevron-left', 'Previous page', () => turn(at - 1)), count, b('chevron-right', 'Next page', () => turn(at + 1)), h('hr'), h('button', { type: 'button', class: 'end', onclick: stop }, icon('x'), 'End', h('kbd', {}, 'Esc'))));
  box.addEventListener('click', () => turn(at + 1));
  box.addEventListener('contextmenu', (e) => { e.preventDefault(); turn(at - 1); });
  box.addEventListener('pointermove', (e) => { if (e.movementX || e.movementY) wake(); });
  box.addEventListener('wheel', (e) => { // one page for each push of the wheel or trackpad
    e.preventDefault();
    if (e.ctrlKey || Math.abs(e.deltaY) < 8 || e.timeStamp - wheel < 380) return;
    wheel = e.timeStamp; turn(at + Math.sign(e.deltaY));
  }, { passive: false });
  document.body.append(box);
  sheet = null;
  turn(app.tab.page);
  addEventListener('keydown', keys, true);
  addEventListener('resize', refit);
  box.focus();
  wake();
  fill(true);
}
export function stop() {
  if (!box) return;
  clearTimeout(idle);
  removeEventListener('keydown', keys, true);
  removeEventListener('resize', refit);
  box.remove();
  box = sheet = null; ahead = [];
  fill(false);
  goTo(at);
  before?.focus?.();
}
window.quireWindowed = stop; // the window left full screen by itself
