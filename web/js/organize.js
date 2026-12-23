// The page grid: reorder, rotate, delete, insert.
import { $, h, popup, toast, settled } from './util.js';
import { app, on, emit, send, pickTool } from './app.js';
import { thumb, refreshMarks } from './panels.js';
import { goTo } from './view.js';
import { show, label } from './keys.js';

const box = $('#organize');
export const chosen = new Set();
let anchor = 0, grid, seen;
export const picked = () => [...chosen].sort((a, b) => a - b);
export const active = () => app.mode === 'pages';

function render() {
  $('#body').classList.toggle('org', active());
  if (!active() || !app.tab) { box.replaceChildren(); return; }
  const t = app.tab, top = box.scrollTop;
  for (const i of [...chosen]) if (i >= t.v.pages.length) chosen.delete(i);
  seen?.disconnect();
  seen = new IntersectionObserver((es) => es.forEach((e) => { if (e.isIntersecting) { seen.unobserve(e.target); const p = t.v.pages[+e.target.dataset.page]; if (p && t === app.tab) e.target.firstChild.replaceWith(thumb(+e.target.dataset.page, size(p))); } }), { root: box, rootMargin: '500px' });
  grid = h('div', { class: 'grid', role: 'listbox', 'aria-multiselectable': 'true' }, t.v.pages.map((p, i) => {
    const w = size(p);
    return h('div', { class: 'sheet' + (chosen.has(i) ? ' on' : ''), role: 'option', tabindex: '0', 'aria-label': `Page ${i + 1}`, 'aria-selected': String(chosen.has(i)), 'data-page': i }, h('div', { class: 'ph', style: `width:${w}px;height:${(w * p.h) / p.w}px` }), String(i + 1));
  }));
  box.replaceChildren(grid);
  [...grid.children].forEach((e) => seen.observe(e));
  box.scrollTop = top;
}
const size = (p) => Math.min(140, (190 * p.w) / p.h);
function mark() { [...grid.children].forEach((e, i) => { e.classList.toggle('on', chosen.has(i)); e.setAttribute('aria-selected', String(chosen.has(i))); }); emit('chrome'); }
export function choose(list) { chosen.clear(); list.forEach((i) => chosen.add(i)); if (grid && active()) mark(); }

box.addEventListener('pointerdown', (e) => {
  if (e.button) return;
  const el = e.target.closest('.sheet');
  if (!el) { if (chosen.size && e.offsetX < box.clientWidth) choose([]); return; }
  const i = +el.dataset.page, multi = e.ctrlKey || e.metaKey;
  let drop = null, drag = false, ghost, later = false;
  if (e.shiftKey) { const [a, b] = [Math.min(anchor, i), Math.max(anchor, i)]; for (let k = a; k <= b; k++) chosen.add(k); mark(); }
  else if (multi) { chosen.has(i) ? chosen.delete(i) : chosen.add(i); anchor = i; mark(); }
  else if (chosen.has(i)) later = true;
  else { choose([i]); anchor = i; }
  const mv = (m) => {
    if (!drag && Math.hypot(m.clientX - e.clientX, m.clientY - e.clientY) < 6) return;
    if (!drag) { drag = true; ghost = h('div', { class: 'toast', style: 'position:fixed;z-index:70;pointer-events:none' }, chosen.size > 1 ? `Move ${chosen.size} pages` : 'Move page'); document.body.append(ghost); [...grid.children].forEach((x, k) => x.classList.toggle('drag', chosen.has(k))); }
    ghost.style.left = m.clientX + 14 + 'px'; ghost.style.top = m.clientY + 12 + 'px';
    const r = box.getBoundingClientRect();
    if (m.clientY < r.top + 50) box.scrollTop -= 14; else if (m.clientY > r.bottom - 50) box.scrollTop += 14;
    grid.querySelectorAll('.before,.after').forEach((x) => x.classList.remove('before', 'after'));
    const o = document.elementFromPoint(m.clientX, m.clientY)?.closest('.sheet');
    if (!o) { drop = null; return; }
    const b = o.getBoundingClientRect(), after = m.clientX > b.left + b.width / 2;
    o.classList.add(after ? 'after' : 'before');
    drop = +o.dataset.page + (after ? 1 : 0);
  };
  const up = () => {
    removeEventListener('pointermove', mv); removeEventListener('pointerup', up);
    ghost?.remove();
    if (!drag) { if (later) { choose([i]); anchor = i; } return; }
    grid.querySelectorAll('.before,.after,.drag').forEach((x) => x.classList.remove('before', 'after', 'drag'));
    if (drop === null) return;
    const ps = picked(), to = drop - ps.filter((p) => p < drop).length;
    moveTo(ps, to);
  };
  addEventListener('pointermove', mv); addEventListener('pointerup', up);
});
function moveTo(ps, to) {
  if (ps.every((p, k) => p === to + k)) return;
  send({ op: 'movePages', pages: ps, to, label: ps.length > 1 ? 'Move pages' : 'Move page' });
  chosen.clear(); ps.forEach((_, k) => chosen.add(to + k));
}
box.addEventListener('dblclick', async (e) => { const el = e.target.closest('.sheet'); if (el) { app.mode = 'view'; await pickTool('select'); goTo(+el.dataset.page); } });
box.addEventListener('keydown', (e) => {
  const el = e.target.closest('.sheet');
  if (!el) return;
  const i = +el.dataset.page;
  if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); e.stopPropagation(); if (e.ctrlKey || e.metaKey) { chosen.has(i) ? chosen.delete(i) : chosen.add(i); mark(); } else choose([i]); anchor = i; }
  const d = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
  if (!d) return;
  e.preventDefault(); e.stopPropagation();
  if (e.altKey) { const ps = chosen.has(i) ? picked() : [i], to = ps[0] + d; if (to >= 0 && to + ps.length <= app.tab.v.pages.length) moveTo(ps, to); } else grid.children[i + d]?.focus();
});
box.addEventListener('contextmenu', (e) => {
  e.preventDefault();
  const el = e.target.closest('.sheet');
  if (!el) return;
  const i = +el.dataset.page;
  if (!chosen.has(i)) choose([i]);
  popup(e.clientX, e.clientY, [
    { icon: 'rotate-cw', label: 'Rotate right', run: () => pageOp('rotate') }, { icon: 'rotate-ccw', label: 'Rotate left', run: () => pageOp('rotateLeft') },
    { icon: 'copy', label: 'Duplicate', run: () => pageOp('duplicate') }, { icon: 'file-output', label: 'Extract to a new file', run: () => emit('extract') }, null,
    { icon: 'trash-2', label: 'Delete', key: show('delete'), run: () => pageOp('delete') }]);
});
export function pageOp(k, pages = picked()) {
  const s = pages.length > 1 ? 'pages' : 'page';
  if (!pages.length) return toast('Select one or more pages first');
  if (k === 'rotate' || k === 'rotateLeft') return send({ op: 'rotate', pages, deg: k === 'rotate' ? 90 : 270, label: 'Rotate ' + s });
  if (k === 'duplicate') { chosen.clear(); return send({ op: 'duplicate', pages, label: 'Duplicate ' + s }); }
  if (pages.length >= app.tab.v.pages.length) return toast('A document needs at least one page', true);
  chosen.clear();
  toast(pages.length > 1 ? `${pages.length} pages deleted. Press ${label('undo')} to bring them back` : `Page deleted. Press ${label('undo')} to bring it back`);
  return send({ op: 'deletePages', pages, label: 'Delete ' + s });
}
const redraw = settled(render);
on('tool', render);
on('tab', () => { chosen.clear(); render(); });
on('view', ({ rev }) => active() && (rev ? redraw() : refreshMarks(box)));
