// The page canvas: layout, zoom, lazy rendering and overlays.
import { $, h, s, icon, clamp, debounce } from './util.js';
import { app, on, emit, annot, assetURL, pageText, pageObjs, pageLinks, send } from './app.js';
import { draw } from './annots.js';
import { userMatrix, rectDisp, lineRects, bounds } from './geom.js';

const canvas = $('#canvas'), host = $('#pages');
let pages = []; // {el,img,mul,top,html,i,near,src}
let watcher;
export const PT = 96 / 72;

export const pageEl = (i) => pages[i];
export const pageAt = (el) => { const p = el?.closest?.('.page'); return p ? pages[+p.dataset.i] : null; };
export function evPt(pg, e) {
  const r = pg.el.getBoundingClientRect(), p = app.tab.v.pages[pg.i];
  return [((e.clientX - r.left) / r.width) * p.w, ((e.clientY - r.top) / r.height) * p.h];
}
export function nearestPage(e) {
  const direct = pageAt(document.elementFromPoint(e.clientX, e.clientY));
  if (direct) return direct;
  let best = null, bd = 1e9;
  for (const p of pages) {
    if (!p.near) continue;
    const r = p.el.getBoundingClientRect(), d = Math.max(r.top - e.clientY, 0, e.clientY - r.bottom);
    if (d < bd) { bd = d; best = p; }
  }
  return best;
}

function build() {
  watcher?.disconnect();
  host.replaceChildren();
  pages = [];
  const t = app.tab;
  if (!t) return;
  watcher = new IntersectionObserver((es) => {
    for (const e of es) {
      const p = pages[+e.target.dataset.i];
      if (!p || p.el !== e.target) continue;
      p.near = e.isIntersecting;
      if (p.near) refresh(p); else unload(p);
    }
  }, { root: canvas, rootMargin: '900px 0px' });
  t.v.pages.forEach((p, i) => {
    const mul = s('svg', { viewBox: `0 0 ${p.w} ${p.h}`, style: 'mix-blend-mode:multiply;pointer-events:none' });
    const top = s('svg', { viewBox: `0 0 ${p.w} ${p.h}`, style: 'pointer-events:none' });
    const html = h('div', { class: 'html' });
    const el = h('div', { class: 'page', 'data-i': i, 'aria-label': `Page ${i + 1}`, style: `width:calc(${p.w}px*var(--z));height:calc(${p.h}px*var(--z))` }, mul, top, html);
    host.append(el);
    pages.push({ el, mul, top, html, i, flds: new Map() });
    watcher.observe(el);
  });
}
// free lets go of a picture at once; browsers keep detached ones for long.
function free(im) { if (im) { im.onload = im.onerror = null; im.remove(); im.removeAttribute('src'); } }
function unload(p) {
  free(p.img); free(p.next); p.img = p.next = null; p.src = '';
  if (!p.html.contains(document.activeElement)) { p.html.replaceChildren(); p.flds.clear(); p.fsig = ''; }
  p.mul.replaceChildren(); p.top.replaceChildren();
}
function refresh(p) { image(p); paint(p); fields(p); }

function image(p) {
  const t = app.tab, pg = t.v.pages[p.i];
  let w = Math.ceil(pg.w * t.zoom * Math.min(devicePixelRatio || 1, 2.5));
  w = Math.min(Math.ceil(w / 64) * 64, 4200);
  const src = `/api/doc/${t.id}/page/${p.i}/image?w=${w}&rev=${t.v.rev}`;
  if (src === p.src) return;
  p.src = src;
  const im = new Image();
  im.draggable = false; im.alt = '';
  free(p.next); p.next = im;
  im.onload = () => {
    if (p.src !== src || !p.near) return;
    free(p.img);
    p.img = im; p.next = null;
    p.el.prepend(im);
    p.html.querySelectorAll('.wait').forEach((f) => f.classList.remove('wait'));
  };
  im.onerror = () => { if (p.src === src) p.src = ''; };
  im.src = src;
}

const MUL = { highlight: 1, marker: 1 };
export function paint(p) {
  if (!p?.near) return;
  const t = app.tab, pg = t.v.pages[p.i], m = userMatrix(pg);
  const low = s('g', { transform: m }), hi = s('g', { transform: m });
  for (const a of t.annots) {
    if (a.page !== p.i) continue;
    if (app.editor?.id === a.id) continue;
    const g = draw(a, assetURL);
    g.style.mixBlendMode = '';
    g.style.pointerEvents = 'auto';
    if (a.note) g.append(s('title', { text: a.note }));
    (MUL[a.type] ? low : hi).append(g);
  }
  const under = s('g');
  hits(p, pg, under);
  p.mul.replaceChildren(low, under);
  p.over = s('g');
  p.live = s('g', { transform: m });
  p.top.replaceChildren(hi, p.live, p.over);
  overlay(p);
}

function hits(p, pg, g) {
  const q = app.tab.search;
  if (!q || app.side !== 'search' || !app.sideOpen || q.rev !== app.tab.v.rev) return;
  q.hits.forEach((x, k) => {
    if (x.page !== p.i) return;
    for (const u of x.quads) g.append(s('path', { transform: userMatrix(pg), class: 'hit' + (k === q.at ? ' now' : ''), d: `M${u[0]} ${u[1]}L${u[2]} ${u[3]}L${u[6]} ${u[7]}L${u[4]} ${u[5]}Z` }));
  });
}

// Selection boxes, handles, editable objects, links, text selection.
export const HANDLES = ['nw', 'n', 'ne', 'e', 'se', 's', 'sw', 'w'];
export function overlay(p) {
  if (!p?.near || !p.over) return;
  const t = app.tab, pg = t.v.pages[p.i], g = p.over;
  g.replaceChildren();
  textSel(p, pg, g);
  if (app.tool === 'select') pageLinks(p.i).then((l) => {
    if (p.over !== g || app.tool !== 'select') return;
    const f = s('g');
    for (const [k, x] of l.entries()) {
      const r = rectDisp(pg, x.rect);
      f.append(s('rect', { class: 'linkbox', style: 'pointer-events:auto', 'data-link': k, x: r[0], y: r[1], width: r[2] - r[0], height: r[3] - r[1] }, s('title', { text: x.uri || `Go to page ${x.page + 1}` })));
    }
    g.prepend(f);
  }, () => {});
  if (app.tool === 'content') pageObjs(p.i).then((l) => {
    if (p.over !== g || app.tool !== 'content') return;
    const f = s('g');
    const size = (o) => (o.rect[2] - o.rect[0]) * (o.rect[3] - o.rect[1]);
    // Small things go on top, so a watermark does not cover the text.
    l.map((o, k) => [o, k]).sort((a, b) => size(b[0]) - size(a[0])).forEach(([o, k]) => {
      const cur = app.obj?.page === p.i && app.obj.k === k, r = cur && app.obj.rect ? app.obj.rect : rectDisp(pg, o.rect);
      if (app.editor?.obj === o) return;
      f.append(s('rect', { class: 'objbox' + (cur ? ' on' : ''), style: 'pointer-events:auto', 'data-obj': k, x: r[0] - 1, y: r[1] - 1, width: r[2] - r[0] + 2, height: r[3] - r[1] + 2 }));
      if (cur && o.kind === 'image') handles(f, r);
    });
    g.append(f);
  }, () => {});
  if (app.editor) return;
  const mine = app.sel.map(annot).filter((a) => a && a.page === p.i);
  for (const a of mine) {
    if (a.type === 'line') {
      if (app.sel.length === 1) [0, 1].forEach((k) => { const r = rectDisp(pg, [a.points[2 * k], a.points[2 * k + 1], a.points[2 * k], a.points[2 * k + 1]]); dot(g, r[0], r[1], 'p' + k); });
      continue;
    }
    const r = rectDisp(pg, bounds(a));
    g.append(s('rect', { class: 'box', x: r[0] - 1.5, y: r[1] - 1.5, width: r[2] - r[0] + 3, height: r[3] - r[1] + 3, rx: 1 }));
    if (app.sel.length === 1 && !a.quads && a.type !== 'note') handles(g, r, a.type === 'text' ? ['e', 'w'] : ['stamp', 'image', 'mark'].includes(a.type) ? ['nw', 'ne', 'se', 'sw'] : HANDLES);
  }
}
function handles(g, r, which = HANDLES) {
  const pad = 1.5, x = { w: r[0] - pad, e: r[2] + pad }, y = { n: r[1] - pad, s: r[3] + pad };
  for (const k of which) {
    const hx = k.includes('w') ? x.w : k.includes('e') ? x.e : (x.w + x.e) / 2, hy = k.includes('n') ? y.n : k.includes('s') ? y.s : (y.n + y.s) / 2;
    dot(g, hx, hy, k);
  }
}
const CUR = { nw: 'nwse-resize', se: 'nwse-resize', ne: 'nesw-resize', sw: 'nesw-resize', n: 'ns-resize', s: 'ns-resize', e: 'ew-resize', w: 'ew-resize' };
function dot(g, x, y, k) {
  const r = 4.5 / app.tab.zoom;
  g.append(s('circle', { cx: x, cy: y, r: r * 2.2, fill: 'transparent', style: `pointer-events:auto;cursor:${CUR[k] || 'move'}`, 'data-h': k }));
  g.append(s('circle', { class: 'handle', cx: x, cy: y, r }));
}

// Text selection may span pages: {a:[page,char], b:[page,char]}
export function selRange() {
  const q = app.tab?.tsel;
  if (!q) return null;
  return q.a[0] < q.b[0] || (q.a[0] === q.b[0] && q.a[1] <= q.b[1]) ? [q.a, q.b] : [q.b, q.a];
}
export function rectsOn(i, t) {
  const r = selRange();
  if (!r || i < r[0][0] || i > r[1][0]) return [];
  return lineRects(app.tab.v.pages[i], t, i === r[0][0] ? r[0][1] : 0, i === r[1][0] ? r[1][1] : t.chars.length - 1);
}
function textSel(p, pg, g) {
  const r = selRange();
  if (!r || p.i < r[0][0] || p.i > r[1][0]) return;
  const add = (t) => { if (p.over === g) for (const q of rectsOn(p.i, t)) g.prepend(s('rect', { class: 'sel-text', x: q[0], y: q[1], width: q[2] - q[0], height: q[3] - q[1] })); };
  const pr = pageText(p.i);
  if (pr.now) add(pr.now); else pr.then(add, () => {});
}
export async function selectedText() {
  const r = selRange();
  if (!r) return '';
  const out = [];
  for (let i = r[0][0]; i <= r[1][0]; i++) {
    const t = await pageText(i);
    out.push(t.chars.slice(i === r[0][0] ? r[0][1] : 0, i === r[1][0] ? r[1][1] + 1 : undefined).join(''));
  }
  return out.join('\n').replace(/\r\n?/g, '\n');
}

// Interactive form fields
export const fieldsLive = () => app.tool === 'select' || app.tool === 'fill';
function fields(p) {
  const t = app.tab, pg = t.v.pages[p.i], list = t.v.fields.filter((f) => f.page === p.i && f.type !== 'button');
  const manage = app.mode === 'forms';
  const sig = JSON.stringify([manage, fieldsLive(), pg, list.map((f) => [f.annot, f.type, f.rect, f.name, f.options, f.readOnly])]);
  if (p.fsig !== sig) {
    p.fsig = sig;
    for (const e of [...p.html.children]) if (!e.classList.contains('inline')) e.remove();
    p.flds.clear();
    for (const f of list) {
      const r = rectDisp(pg, f.rect);
      const st = `left:${(r[0] / pg.w) * 100}%;top:${(r[1] / pg.h) * 100}%;width:${((r[2] - r[0]) / pg.w) * 100}%;height:${((r[3] - r[1]) / pg.h) * 100}%;`;
      const e = control(f, r, st, p);
      if (!e) continue;
      p.html.append(e);
      p.flds.set(f.annot, e);
      if (manage) p.html.append(h('div', { class: 'fldname', style: st + 'width:auto;height:auto' }, f.name, h('button', { title: `Delete field ${f.name}`, 'aria-label': `Delete field ${f.name}`, onclick: () => send({ op: 'removeField', page: p.i, at: f.annot, label: 'Delete field' }) }, icon('x'))));
    }
  }
  for (const f of list) {
    const e = p.flds.get(f.annot);
    if (!e || e === document.activeElement) continue;
    if (e.tagName === 'SELECT') e.value = f.value; else if (e.tagName !== 'BUTTON') { e.value = f.value; } else if (f.type !== 'signature') e.setAttribute('aria-checked', String(!!f.checked));
  }
}
function control(f, r, st, p) {
  const fill = (x, e) => { e?.classList.add('wait'); send({ op: 'fill', label: 'Fill in field', fill: [{ page: p.i, annot: f.annot, value: '', selected: 0, ...x }] }); };
  const H = r[3] - r[1], size = f.fontSize || (f.multiline ? 11 : clamp(H * 0.62, 6, 13));
  const live = fieldsLive();
  const base = { class: 'fld', title: f.label || f.name, 'aria-label': f.label || f.name, disabled: f.readOnly || !live, style: st + `font-size:calc(${size}px*var(--z));${live ? '' : 'pointer-events:none;'}` };
  switch (f.type) {
    case 'text': {
      const e = h(f.multiline ? 'textarea' : 'input', { ...base, type: f.multiline ? null : f.password ? 'password' : 'text', required: f.required, spellcheck: 'false' });
      e.addEventListener('change', () => fill({ value: e.value }, e));
      e.addEventListener('keydown', (x) => { if (x.key === 'Enter' && !f.multiline) e.blur(); });
      return e;
    }
    case 'combo': case 'list': {
      const e = h('select', { ...base }, h('option', { value: '' }), (f.options || []).map((o) => h('option', { value: o }, o)));
      e.addEventListener('change', () => { if (e.selectedIndex) fill({ value: e.value, selected: e.selectedIndex - 1 }, e); });
      return e;
    }
    case 'check': case 'radio':
      return h('button', { ...base, role: f.type === 'radio' ? 'radio' : 'checkbox', onclick: () => {
        const now = app.tab.v.fields.find((x) => x.page === p.i && x.annot === f.annot);
        fill({ checked: f.type === 'radio' ? true : !now?.checked });
      } });
    case 'signature':
      return h('button', { ...base, title: 'Sign here', onclick: () => emit('signhere', { page: p.i, rect: f.rect }) });
  }
  return null;
}

// Zoom and navigation
export function setZoom(z, fit = '', at) {
  const t = app.tab;
  if (!t) return;
  z = clamp(z, 0.12 * PT, 8 * PT);
  const r = canvas.getBoundingClientRect();
  const ax = at ? at.clientX : r.left + r.width / 2, ay = at ? at.clientY : r.top + r.height / 2;
  let anchor = null;
  for (const p of pages) { const b = p.el.getBoundingClientRect(); if (b.bottom >= ay || p === pages[pages.length - 1]) { anchor = [p, (ax - b.left) / b.width, (ay - b.top) / b.height]; break; } }
  t.zoom = z; t.fit = fit;
  host.style.setProperty('--z', z);
  if (anchor) {
    const b = anchor[0].el.getBoundingClientRect();
    canvas.scrollLeft += b.left + anchor[1] * b.width - ax;
    canvas.scrollTop += b.top + anchor[2] * b.height - ay;
  }
  pages.forEach((p) => p.near && overlay(p));
  crisp();
  emit('zoom');
}
const crisp = debounce(() => pages.forEach((p) => p.near && image(p)), 140);
// Modes with a settings card keep room for it, so it never hides the page.
const gutter = () => !['view', 'pages', 'convert'].includes(app.mode) && canvas.clientWidth > 760;
export function fitTo(kind) {
  const t = app.tab, p = t?.v.pages[t.page] || t?.v.pages[0];
  if (!p || !canvas.clientWidth) return;
  const w = (canvas.clientWidth - 52 - (gutter() ? 262 : 0)) / (kind === 'page' ? p.w : Math.max(...t.v.pages.map((x) => x.w))), hgt = (canvas.clientHeight - 48) / p.h;
  setZoom(kind === 'page' ? Math.min(w, hgt) : Math.min(w, 1.5 * PT), kind);
}
export function goTo(i, user) {
  const p = pages[clamp(i, 0, pages.length - 1)];
  if (!p) return;
  let y = p.el.offsetTop - 14;
  if (user) { const pg = app.tab.v.pages[p.i], r = rectDisp(pg, user); y = p.el.offsetTop + r[1] * app.tab.zoom - canvas.clientHeight * 0.35; }
  canvas.scrollTop = y;
}
const track = () => {
  const t = app.tab;
  if (!t || !pages.length || !canvas.clientHeight) return;
  t.top = canvas.scrollTop;
  const mid = canvas.scrollTop + canvas.clientHeight * 0.4;
  let lo = 0, hi = pages.length - 1;
  while (lo < hi) { const m = (lo + hi + 1) >> 1; if (pages[m].el.offsetTop <= mid) lo = m; else hi = m - 1; }
  if (lo !== t.page) { t.page = lo; emit('page'); }
};
canvas.addEventListener('scroll', track, { passive: true });
canvas.addEventListener('wheel', (e) => {
  if (!e.ctrlKey && !e.metaKey) return;
  e.preventDefault();
  setZoom(app.tab.zoom * Math.exp(-clamp(e.deltaY, -60, 60) * 0.0045), '', e);
}, { passive: false });
// Pinching on a Mac trackpad.
let pinch = 1;
canvas.addEventListener('gesturestart', (e) => { e.preventDefault(); pinch = app.tab?.zoom || 1; });
canvas.addEventListener('gesturechange', (e) => { e.preventDefault(); if (app.tab) setZoom(pinch * e.scale, '', e); });
new ResizeObserver(() => { if (app.tab?.fit) fitTo(app.tab.fit); }).observe(canvas);

export const repaint = (set) => pages.forEach((p) => p.near && (!set || set.has(p.i)) && paint(p));
export const reoverlay = () => pages.forEach((p) => p.near && overlay(p));

on('tab', () => {
  build();
  const t = app.tab;
  if (!t) return;
  host.style.setProperty('--z', t.zoom);
  $('#body').classList.toggle('gut', gutter());
  const top = t.top;
  if (t.fit) fitTo(t.fit);
  canvas.scrollTop = top;
  emit('page');
});
on('view', ({ old }) => {
  const v = app.tab.v;
  const same = old.pages.length === v.pages.length && old.pages.every((p, i) => p.w === v.pages[i].w && p.h === v.pages[i].h);
  if (!same) {
    const at = app.tab.page, el = pages[at]?.el, frac = el ? (canvas.scrollTop - el.offsetTop) / el.offsetHeight : 0;
    app.tab.tsel = null;
    app.tab.page = clamp(at, 0, v.pages.length - 1);
    build();
    if (app.tab.fit) fitTo(app.tab.fit);
    const now = pages[app.tab.page].el;
    canvas.scrollTop = now.offsetTop + Math.min(frac, 1) * now.offsetHeight;
    track();
    emit('page');
  } else pages.forEach((p) => p.near && refresh(p));
});
on('annots', repaint);
on('sel', reoverlay);
on('tool', () => {
  const body = $('#body'), had = body.classList.contains('gut');
  if (body.classList.toggle('gut', gutter()) !== had && app.tab?.fit) fitTo(app.tab.fit);
  canvas.dataset.cur = { hand: 'hand', eraser: 'erase', select: '', content: '', fill: '' }[app.tool] ?? (['highlight', 'underline', 'strike', 'squiggly', 'text'].includes(app.tool) ? 'text' : 'cross');
  if (app.tab) { if (app.tool !== 'select') app.tab.tsel = null; pages.forEach((p) => p.near && (paint(p), fields(p))); }
});
on('hits', () => repaint());
