// What the pointer does on a page, for every tool.
import { show, label } from './keys.js';
import { $, h, s, uid, clamp, fail, popup, toast, api, upload } from './util.js';
import { app, emit, put, remove, select, annot, send, pickTool, finishEdit, pageText, pageObjs, pageLinks } from './app.js';
import { evPt, pageAt, nearestPage, pageEl, paint, overlay, reoverlay, rectsOn, selRange, selectedText, goTo } from './view.js';
import { toUser, toDisp, rectDisp, rectUser, quadUser, norm, warp, bounds, charAt, inkType, quadType } from './geom.js';
import { draw, wrap, textHeight, measure, pencilOutline, exotic, FAMILY, NAMES } from './annots.js';

const canvas = $('#canvas');
const QUAD = ['highlight', 'underline', 'strike', 'squiggly'];
const INK = ['pen', 'pencil', 'marker'];
const SHAPE = ['rect', 'ellipse', 'line', 'arrow'];
const RECT = ['link', 'redact', 'crop', 'cert', 'fieldText', 'fieldCheck', 'fieldCombo'];
export const STAMPS = [['APPROVED', '#1f7a4d'], ['DRAFT', '#5f6b67'], ['REVIEWED', '#1b5fa8'], ['CONFIDENTIAL', '#b3261e'], ['PAID', '#1f7a4d'], ['VOID', '#b3261e'], ['FINAL', '#1b5fa8'], ['COPY', '#5f6b67']];

let g = null; // the gesture in progress
let space = false;
addEventListener('keydown', (e) => { if (e.code === 'Space' && !typing(e.target)) { space = true; canvas.style.cursor = 'grab'; e.preventDefault(); } });
addEventListener('keyup', (e) => { if (e.code === 'Space') { space = false; canvas.style.cursor = ''; } });
export const typing = (e) => !!e?.closest?.('input,textarea,select,[contenteditable]');
const page = (i) => app.tab.v.pages[i];
const base = (type, i, x) => ({ id: uid(), page: i, type, ...x });

// Without this the browser moves focus to the canvas after we placed it.
canvas.addEventListener('mousedown', (e) => { if (!e.target.closest('.fld,.fldname,.inline')) e.preventDefault(); });
canvas.addEventListener('pointerdown', async (e) => {
  if (e.button === 1 || (e.button === 0 && (space || app.tool === 'hand'))) return pan(e);
  if (e.button !== 0 || !app.tab) return;
  if (e.target.closest('.fld,.fldname,.inline')) return;
  if (app.editor) { e.preventDefault(); await finishEdit(); if (['select', 'text'].includes(app.tool)) return; }
  const pg = pageAt(e.target);
  if (typing(document.activeElement)) document.activeElement.blur();
  canvas.focus({ preventScroll: true });
  if (!pg) { clearSel(); return; }
  e.preventDefault();
  const at = evPt(pg, e), T = app.tool;
  if (app.tab.v.security.restricted && !['select', 'fill'].includes(T)) return emit('restricted');
  if (T === 'select' || T === 'fill') return pointer(e, pg, at);
  if (T === 'content') return content(e, pg, at);
  if (QUAD.includes(T) || T === 'redact') return textDrag(e, pg, at, T);
  if (INK.includes(T)) return ink(e, pg, at, T);
  if (T === 'eraser') return erase(e, pg);
  if (SHAPE.includes(T) || RECT.includes(T)) return rubber(e, pg, at, T);
  if (T === 'text') return newText(pg, at);
  place(pg, at, T);
});

// Runs a gesture until the pointer is released.
function track(e, move, up) {
  try { canvas.setPointerCapture(e.pointerId); } catch {}
  let dead = false;
  const mv = (x) => { if (x.pointerId === e.pointerId) move(x); };
  const end = (x) => {
    if (dead || (x.pointerId !== undefined && x.pointerId !== e.pointerId)) return;
    dead = true; g = null;
    canvas.removeEventListener('pointermove', mv); canvas.removeEventListener('pointerup', end); canvas.removeEventListener('pointercancel', end);
    up(x, x.type !== 'pointerup');
  };
  canvas.addEventListener('pointermove', mv); canvas.addEventListener('pointerup', end); canvas.addEventListener('pointercancel', end);
  g = { cancel: () => end({ type: 'cancel' }) };
}
export const cancelGesture = () => { if (!g) return false; g.cancel(); return true; };

function pan(e) {
  e.preventDefault();
  const x = e.clientX, y = e.clientY, l = canvas.scrollLeft, t = canvas.scrollTop;
  canvas.classList.add('grab');
  track(e, (m) => { canvas.scrollLeft = l - (m.clientX - x); canvas.scrollTop = t - (m.clientY - y); }, () => canvas.classList.remove('grab'));
}
export function clearSel() {
  emit('pop');
  const had = app.sel.length || app.tab?.tsel || app.obj;
  if (app.tab) app.tab.tsel = null;
  app.sel = []; app.obj = null;
  if (had) emit('sel');
}

// ---- Select tool -------------------------------------------------------
function pointer(e, pg, at) {
  const hd = e.target.closest('[data-h]');
  if (hd) return resize(e, pg, annot(app.sel[0]), hd.dataset.h);
  const el = e.target.closest('.ann'), a = el && annot(el.dataset.id);
  const link = e.target.closest('[data-link]');
  emit('pop');
  if (a && !quadType(a.type)) {
    let ids = app.sel;
    if (e.shiftKey) ids = ids.includes(a.id) ? ids.filter((x) => x !== a.id) : [...ids, a.id];
    else if (!ids.includes(a.id)) ids = [a.id];
    app.tab.tsel = null;
    const again = app.sel.length === 1 && app.sel[0] === a.id;
    select(ids);
    return move(e, pg, ids, () => { if (again && a.type === 'text') editText(annot(a.id)); });
  }
  // Text selection; a plain click falls through to links and markup.
  app.sel = []; app.obj = null; app.tab.tsel = null;
  emit('sel');
  const t0 = pageText(pg.i);
  let start = -1, moved = false, last = e;
  const go = (t) => { start = charAt(page(pg.i), t, at[0], at[1], true); if (moved) step(last); };
  if (t0.now) go(t0.now); else t0.then(go, () => {});
  const step = async (m) => {
    last = m;
    if (Math.hypot(m.clientX - e.clientX, m.clientY - e.clientY) > 3) moved = true;
    if (!moved || start < 0) return;
    const q = nearestPage(m);
    if (!q) return;
    const t = await pageText(q.i), k = charAt(page(q.i), t, ...evPt(q, m), true);
    if (k < 0) return;
    app.tab.tsel = { a: [pg.i, start], b: [q.i, k] };
    reoverlay();
  };
  track(e, step, async (m, cancelled) => {
    if (cancelled) return;
    if (moved) { if (app.tab.tsel) emit('pop', m); return; }
    if (e.detail === 2 || e.detail === 3) return wordSel(pg, at, e.detail, m);
    if (a) return select([a.id]);
    if (link) {
      const l = (await pageLinks(pg.i))[+link.dataset.link];
      follow(l.uri, l.page);
    }
  });
}
export function follow(uri, to) {
  if (uri) api('openurl', { URL: uri }).then(() => toast('Opening ' + uri), fail);
  else if (to >= 0) goTo(to);
}
async function wordSel(pg, at, n, m) {
  const t = await pageText(pg.i);
  let a = charAt(page(pg.i), t, ...at), b = a;
  if (a < 0) return;
  const ok = n === 3 ? (c) => !/[\r\n]/.test(c) : (c) => /[\p{L}\p{N}_'’-]/u.test(c);
  if (!ok(t.chars[a])) return;
  while (a > 0 && ok(t.chars[a - 1])) a--;
  while (b < t.chars.length - 1 && ok(t.chars[b + 1])) b++;
  app.tab.tsel = { a: [pg.i, a], b: [pg.i, b] };
  reoverlay();
  emit('pop', m);
}

function preview(pg, list) {
  const L = pageEl(pg.i);
  L.live.replaceChildren(...list.map((a) => { const x = draw(a, (id) => `/api/doc/${app.tab.id}/asset/${id}`); x.style.pointerEvents = 'none'; return x; }));
}
const hideDrawn = (pg, ids, v) => pg.el.querySelectorAll('.ann').forEach((x) => { if (ids.includes(x.dataset.id) && !pg.live.contains(x)) x.style.visibility = v ? 'hidden' : ''; });

function move(e, pg, ids, click) {
  const from = evPt(pg, e), p = page(pg.i), orig = ids.map(annot).filter((a) => a && a.page === pg.i && !quadType(a.type));
  let now = null;
  track(e, (m) => {
    let [x, y] = evPt(pg, m), dx = x - from[0], dy = y - from[1];
    if (!now && Math.hypot(dx, dy) * app.tab.zoom < 4) return;
    if (m.shiftKey) Math.abs(dx) > Math.abs(dy) ? (dy = 0) : (dx = 0);
    now = orig.map((a) => shift(p, a, dx, dy));
    hideDrawn(pg, ids, true);
    preview(pg, now);
    pg.over.style.visibility = 'hidden';
  }, (m, cancelled) => {
    if (now && !cancelled) put(now, 'Move ' + (now.length > 1 ? 'items' : NAMES[now[0].type][0].toLowerCase()));
    else { paint(pg); if (!cancelled) click?.(); }
  });
}
export function shift(p, a, dx, dy) { return warp(a, (x, y) => { const d = toDisp(p, x, y); return toUser(p, d[0] + dx, d[1] + dy); }); }

function resizeRect(r, k, x, y, keep) {
  let [a, b, c, d] = r;
  const ox = k.includes('w') ? c : a, oy = k.includes('n') ? d : b;
  if (k.includes('w')) a = Math.min(x, c - 4); if (k.includes('e')) c = Math.max(x, a + 4);
  if (k.includes('n')) b = Math.min(y, d - 4); if (k.includes('s')) d = Math.max(y, b + 4);
  if (keep && k.length === 2) {
    const f = Math.max((c - a) / (r[2] - r[0]), (d - b) / (r[3] - r[1])), W = (r[2] - r[0]) * f, H = (r[3] - r[1]) * f;
    [a, c] = k.includes('w') ? [ox - W, ox] : [ox, ox + W];
    [b, d] = k.includes('n') ? [oy - H, oy] : [oy, oy + H];
  }
  return [a, b, c, d];
}
function resize(e, pg, a, k) {
  const p = page(pg.i);
  let now = null;
  const r0 = a.type === 'line' ? null : rectDisp(p, bounds(a));
  const keep = ['stamp', 'image', 'mark'].includes(a.type);
  track(e, (m) => {
    let [x, y] = evPt(pg, m);
    if (k[0] === 'p') {
      const i = +k[1], o = toDisp(p, a.points[2 - 2 * i], a.points[3 - 2 * i]);
      if (m.shiftKey) [x, y] = snap(o, x, y);
      const pts = a.points.slice(); [pts[2 * i], pts[2 * i + 1]] = toUser(p, x, y);
      now = { ...a, points: pts };
    } else {
      const r = resizeRect(r0, k, x, y, keep ? !m.shiftKey : m.shiftKey);
      const sx = (r[2] - r[0]) / Math.max(r0[2] - r0[0], 0.01), sy = (r[3] - r[1]) / Math.max(r0[3] - r0[1], 0.01);
      now = warp(a, (ux, uy) => { const d = toDisp(p, ux, uy); return toUser(p, r[0] + (d[0] - r0[0]) * sx, r[1] + (d[1] - r0[1]) * sy); });
      if (a.type === 'text') now = refit({ ...now }, true);
    }
    hideDrawn(pg, [a.id], true);
    preview(pg, [now]);
    pg.over.style.visibility = 'hidden';
  }, async (m, cancelled) => {
    if (!now || cancelled) return paint(pg);
    if (now.type === 'text') await rasterise(now).catch(fail);
    put(now, 'Resize');
  });
}
const snap = (o, x, y) => { const an = Math.round(Math.atan2(y - o[1], x - o[0]) / (Math.PI / 12)) * (Math.PI / 12), d = Math.hypot(x - o[0], y - o[1]); return [o[0] + Math.cos(an) * d, o[1] + Math.sin(an) * d]; };

// ---- Drawing -----------------------------------------------------------
function ink(e, pg, at, T) {
  const p = page(pg.i), o = app.tools[T], pts = [...at];
  const make = () => {
    const user = [];
    for (let i = 0; i < pts.length; i += 2) user.push(...toUser(p, pts[i], pts[i + 1]));
    const a = base(T, pg.i, { color: o.color, width: o.width, opacity: o.opacity, strokes: [user] });
    if (T === 'pencil') a.outline = pencilOutline(user, o.width);
    return a;
  };
  preview(pg, [make()]);
  if (T === 'marker') pg.live.style.mixBlendMode = 'multiply';
  track(e, (m) => {
    if (m.shiftKey) { const [x, y] = snap(at, ...evPt(pg, m)); pts.length = 2; pts.push(x, y); }
    else for (const c of m.getCoalescedEvents?.().length ? m.getCoalescedEvents() : [m]) {
      const [x, y] = evPt(pg, c), n = pts.length;
      if (Math.hypot(x - pts[n - 2], y - pts[n - 1]) * app.tab.zoom > 1.5) pts.push(x, y);
    }
    preview(pg, [make()]);
  }, (m, cancelled) => { if (cancelled) paint(pg); else put(make(), NAMES[T][0]); });
}
function erase(e, pg) {
  const gone = new Set();
  const hit = (m) => {
    for (const [dx, dy] of [[0, 0], [5, 0], [-5, 0], [0, 5], [0, -5]]) {
      const el = document.elementFromPoint(m.clientX + dx, m.clientY + dy)?.closest?.('.ann'), a = el && annot(el.dataset.id);
      if (a && inkType(a.type)) { gone.add(a.id); el.style.visibility = 'hidden'; }
    }
  };
  hit(e);
  track(e, hit, (m, cancelled) => { if (gone.size && !cancelled) remove([...gone], 'Erase'); else paint(pg); });
}
function rubber(e, pg, at, T) {
  const p = page(pg.i), shape = SHAPE.includes(T), o = app.tools[T] || {};
  let a = null, r = null;
  track(e, (m) => {
    let [x, y] = evPt(pg, m);
    x = clamp(x, 0, p.w); y = clamp(y, 0, p.h);
    if (T === 'line' || T === 'arrow') {
      if (m.shiftKey) [x, y] = snap(at, x, y);
      a = base('line', pg.i, { color: o.color, width: o.width, opacity: o.opacity, dash: o.dash, arrow: T === 'arrow', points: [...toUser(p, ...at), ...toUser(p, x, y)] });
    } else {
      if (m.shiftKey && shape) { const d = Math.max(Math.abs(x - at[0]), Math.abs(y - at[1])); x = at[0] + Math.sign(x - at[0] || 1) * d; y = at[1] + Math.sign(y - at[1] || 1) * d; }
      r = norm(...at, x, y);
      a = shape ? base(T, pg.i, { color: o.color, fill: o.fill, width: o.width, opacity: o.opacity, dash: o.dash, rect: rectUser(p, r) }) : null;
    }
    if (a) preview(pg, [a]); else rub(pg, r);
  }, (m, cancelled) => {
    const big = r && r[2] - r[0] > 3 && r[3] - r[1] > 3;
    if (cancelled) return paint(pg);
    if (shape) { if (a && (big || (a.points && Math.hypot(a.points[2] - a.points[0], a.points[3] - a.points[1]) > 3))) put(a, a.arrow ? 'Arrow' : NAMES[a.type][0]); else paint(pg); return; }
    if (!big) {
      if (T.startsWith('field')) { const [w, hh] = T === 'fieldCheck' ? [14, 14] : [160, 22]; r = [at[0], at[1], Math.min(p.w, at[0] + w), Math.min(p.h, at[1] + hh)]; }
      else { paint(pg); if (T === 'cert') emit('area', { tool: T, page: pg.i, rect: rectUser(p, norm(at[0], at[1], Math.min(p.w, at[0] + 210), Math.min(p.h, at[1] + 70))) }); return; }
    }
    emit('area', { tool: T, page: pg.i, rect: rectUser(p, r), disp: r });
  });
}
export function rub(pg, r) { pageEl(pg.i).over.replaceChildren(s('rect', { class: 'rubber', x: r[0], y: r[1], width: r[2] - r[0], height: r[3] - r[1] })); }

// Highlighter and friends follow the text; on scans they mark a rectangle.
async function textDrag(e, pg, at, T) {
  const p = page(pg.i);
  let t = null, start = -1, end = -1, r = null, last = null, onText = false;
  const ready = pageText(pg.i).then((x) => { t = x; start = charAt(p, t, ...at, false); onText = start >= 0; if (!onText && QUAD.includes(T)) { start = charAt(p, t, ...at, true); onText = start >= 0 && near(start); } if (last) step(last); }, () => {});
  const near = (i) => { const q = rectDisp(p, t.boxes.slice(4 * i, 4 * i + 4)), d = 18; return at[0] > q[0] - d && at[0] < q[2] + d && at[1] > q[1] - d && at[1] < q[3] + d; };
  const o = app.tools[T];
  const rects = () => { app.tab.tsel = { a: [pg.i, start], b: [pg.i, end] }; const q = rectsOn(pg.i, t); app.tab.tsel = null; return q; };
  const make = () => {
    const rs = onText ? (end < 0 ? [] : rects()) : r && r[2] - r[0] > 2 && r[3] - r[1] > 2 ? [r] : [];
    if (!rs.length) return [];
    if (T === 'redact') return rs.map((q) => base('redact', pg.i, { rect: rectUser(p, onText ? [q[0] - 0.6, q[1], q[2] + 0.6, q[3]] : q), fill: o.fill, text: o.text }));
    return [base(T, pg.i, { color: o.color, quads: rs.map((q) => quadUser(p, q)) })];
  };
  const step = (m) => {
    last = m;
    if (!t) return;
    const [x, y] = evPt(pg, m);
    if (onText) end = charAt(p, t, x, y, true); else r = norm(at[0], at[1], clamp(x, 0, p.w), clamp(y, 0, p.h));
    preview(pg, make());
    if (T === 'highlight') pg.live.style.mixBlendMode = 'multiply';
  };
  track(e, step, async (m, cancelled) => {
    await ready;
    if (!cancelled && last && t) { const l = make(); if (l.length) return put(l, NAMES[T][0]); }
    paint(pg);
  });
}
// Turns the current text selection into markup.
export async function markSelection(T) {
  const r = selRange(), out = [], o = app.tools[T];
  if (!r) return;
  for (let i = r[0][0]; i <= r[1][0]; i++) {
    const rs = rectsOn(i, await pageText(i)), p = page(i);
    if (!rs.length) continue;
    if (T === 'redact') out.push(...rs.map((q) => base('redact', i, { rect: rectUser(p, [q[0] - 0.6, q[1], q[2] + 0.6, q[3]]), fill: o.fill, text: o.text })));
    else out.push(base(T, i, { color: o.color, quads: rs.map((q) => quadUser(p, q)) }));
  }
  clearSel();
  if (out.length) put(out, NAMES[T][0]);
  return out;
}
export async function copyText(t) {
  t ??= await selectedText();
  if (!t) return;
  const e = h('textarea', { style: 'position:fixed;opacity:0;user-select:text;-webkit-user-select:text' });
  e.value = t;
  document.body.append(e); e.select();
  let ok = document.execCommand('copy');
  e.remove();
  if (!ok) ok = await navigator.clipboard.writeText(t).then(() => true, () => false);
  toast(ok ? 'Copied' : 'Copying was blocked', !ok);
}

// ---- Click to place ----------------------------------------------------
export function boxAt(p, x, y, W, H) { // keeps the box on the page
  W = Math.min(W, p.w); H = Math.min(H, p.h);
  x = clamp(x, 0, p.w - W); y = clamp(y, 0, p.h - H);
  return rectUser(p, [x, y, x + W, y + H]);
}
async function place(pg, at, T) {
  const p = page(pg.i), rot = p.rotate, c = (W, H) => boxAt(p, at[0] - W / 2, at[1] - H / 2, W, H);
  if (T === 'note') {
    const a = base('note', pg.i, { color: app.tools.note.color, rot, rect: c(22, 22) });
    put(a, 'Note'); await pickTool('select'); select([a.id]); emit('focusnote');
  } else if (T === 'stamp') {
    const o = app.tools.stamp, H = 34;
    put(base('stamp', pg.i, { text: o.text, color: o.color, opacity: o.opacity, rot, rect: c(Math.max(90, measure(o.text, { size: H * 0.52, bold: true }) + H), H) }), 'Stamp');
  } else if (T.startsWith('mark')) {
    const kind = T.slice(4).toLowerCase(), z = app.tools.mark.size;
    put(base('mark', pg.i, { kind, color: app.tools.mark.color, rot, rect: c(z, z) }), NAMES.mark[0]);
  } else if (T === 'date') {
    const a = fresh(new Date().toLocaleDateString(undefined, { day: 'numeric', month: 'long', year: 'numeric' }));
    a.page = pg.i; a.rot = rot; a.lines = [a.text];
    a.rect = c(measure(a.text, a) + 9, textHeight(a));
    put(a, 'Date'); await pickTool('select'); select([a.id]);
  } else if (T === 'image' && app.placing) placeImage(app.placing, pg.i, at);
}
// img: {blob: Blob, w, h, label, width?} dropped at a point or mid-page.
export async function placeImage(img, i = app.tab.page, at) {
  const p = page(i);
  at ||= [p.w / 2, p.h * 0.45];
  const f = Math.min(1, (img.width || p.w * 0.45) / img.w, (p.h * 0.6) / img.h), W = img.w * f, H = img.h * f;
  try {
    const a = base('image', i, { asset: await upload(img.blob), rot: p.rotate, rect: boxAt(p, at[0] - W / 2, at[1] - H / 2, W, H) });
    if (app.tool !== 'select') await pickTool('select');
    put(a, img.label || 'Picture');
    select([a.id]);
  } catch (e) { fail(e); }
}

// ---- Text boxes --------------------------------------------------------
const BASE = { sans: 0.9465, serif: 0.9375, mono: 0.8665 }; // where browsers put the first baseline
const fresh = (text) => { const o = app.tools.text; return base('text', 0, { text, color: o.color, family: o.family, size: o.size, bold: o.bold, italic: o.italic, align: o.align, fill: o.fill, opacity: o.opacity }); };
function newText(pg, at) {
  const p = page(pg.i), a = fresh('');
  a.page = pg.i; a.rot = p.rotate; a.lines = [''];
  const H = textHeight(a);
  a.rect = rectUser(p, [at[0] - 4, at[1] - H / 2, at[0] + 20, at[1] + H / 2]);
  editText(a, true);
}
const local = (p, a) => { const r = rectDisp(p, a.rect), q = (p.rotate - (a.rot || 0) + 360) % 360, sw = q % 180; const w = r[2] - r[0], hh = r[3] - r[1]; return { r, q, W: sw ? hh : w, H: sw ? w : hh }; };

// Re-wraps a text box and grows it to fit, keeping its top left corner still.
export function refit(a, wrapIt) {
  const p = page(a.page), L = local(p, a);
  let W = L.W;
  if (wrapIt) a.lines = wrap(a, W); else { a.lines = a.text.split('\n'); W = Math.max(...a.lines.map((l) => measure(l, a)), 2) + 9; }
  const H = textHeight(a), r = L.r;
  const nr = { 0: [r[0], r[1], r[0] + W, r[1] + H], 90: [r[2] - H, r[1], r[2], r[1] + W], 180: [r[2] - W, r[3] - H, r[2], r[3]], 270: [r[0], r[3] - W, r[0] + H, r[3]] }[L.q];
  a.rect = rectUser(p, nr);
  return a;
}
export const isWrapped = (a) => a.lines && a.lines.join('\n') !== a.text;
export async function rasterise(a) { // scripts the built-in fonts lack are kept as a picture
  if (!exotic(a.text)) { delete a.asset; delete a.kind; return; }
  a.kind = 'raster';
  const L = local(page(a.page), a), k = 4, c = h('canvas', { width: Math.ceil(L.W * k), height: Math.ceil(L.H * k) }), x = c.getContext('2d');
  x.scale(k, k); x.fillStyle = a.color; x.textAlign = a.align;
  x.font = `${a.italic ? 'italic ' : ''}${a.bold ? '700 ' : ''}${a.size}px ${FAMILY[a.family]},sans-serif`;
  a.lines.forEach((l, i) => x.fillText(l, a.align === 'center' ? L.W / 2 : a.align === 'right' ? L.W - 4 : 4, 4 + a.size * (0.93 + 1.2 * i)));
  a.asset = await upload(await new Promise((ok) => c.toBlob(ok, 'image/png')));
}
export function editText(a0, isNew) {
  let a = structuredClone(a0), wrapped = isWrapped(a);
  const pg = pageEl(a.page), p = page(a.page);
  const el = h('textarea', { class: 'inline', spellcheck: 'false', 'aria-label': 'Text' });
  el.value = a.text;
  const lay = () => {
    refit(a, wrapped);
    const r = rectDisp(p, a.rect);
    if (!wrapped && !(a.rot !== p.rotate) && r[2] > p.w - 2 && r[0] < p.w - 40) { wrapped = true; a.rect = rectUser(p, [r[0], r[1], p.w - 4, r[3]]); refit(a, true); }
    const L = local(p, a), cx = (L.r[0] + L.r[2]) / 2, cy = (L.r[1] + L.r[3]) / 2, z = (v) => `calc(${v}px*var(--z))`;
    const up = (0.93 - (BASE[a.family] || 0.93)) * a.size;
    el.style.cssText = `left:${z(cx - L.W / 2)};top:${z(cy - L.H / 2)};width:${z(L.W + 1)};height:${z(L.H)};transform:rotate(${L.q}deg);padding:${z(Math.max(0, 4 + up))} ${z(3.5)} 0 ${z(4)};font:${a.italic ? 'italic ' : ''}${a.bold ? 700 : 400} ${z(a.size)}/1.2 ${FAMILY[a.family]};color:${a.color};text-align:${a.align || 'left'};background:${a.fill || '#ffffffd9'};white-space:${wrapped ? 'pre-wrap' : 'pre'};overflow-wrap:anywhere;min-height:0;border-radius:0`;
  };
  el.addEventListener('input', () => { a.text = el.value.replace(/\t/g, '    '); lay(); });
  el.addEventListener('keydown', (e) => { if (e.key === 'Escape') { e.stopPropagation(); finishEdit(); } });
  app.editor = {
    id: a.id, annot: () => a, el,
    update(patch) { Object.assign(a, patch); lay(); el.focus(); },
    async commit() {
      el.remove();
      paint(pg);
      if (!a.text.trim()) { if (!isNew) remove([a.id], 'Delete text'); emit('sel'); return; }
      if (isNew || JSON.stringify(a) !== JSON.stringify(a0)) { await rasterise(a).catch(fail); put(a, isNew ? 'Text box' : 'Edit text'); }
      if (app.tool === 'text') app.tool = 'select', emit('tool');
      select([a.id]);
    },
  };
  app.sel = [];
  paint(pg);
  pg.html.append(el);
  lay();
  el.focus({ preventScroll: true });
  if (!isNew) el.select();
  emit('sel');
}

// ---- Editing the page's own text and pictures --------------------------
async function content(e, pg, at) {
  const hd = e.target.closest('[data-h]'), el = e.target.closest('[data-obj]');
  const objs = await pageObjs(pg.i).catch(fail);
  const p = page(pg.i), rev = app.tab.v.rev;
  if (!objs || (!hd && !el)) return clearSel();
  const k = hd ? app.obj.k : +el.dataset.obj, o = objs[k], r0 = rectDisp(p, o.rect);
  const same = app.obj?.page === pg.i && app.obj.k === k;
  app.obj = { page: pg.i, k, o, rev };
  app.sel = [];
  if (!same) emit('sel');
  let r = null;
  track(e, (m) => {
    const [x, y] = evPt(pg, m);
    if (!r && Math.hypot(x - at[0], y - at[1]) * app.tab.zoom < 4) return;
    r = hd ? resizeRect(r0, hd.dataset.h, x, y, !m.shiftKey) : [r0[0] + x - at[0], r0[1] + y - at[1], r0[2] + x - at[0], r0[3] + y - at[1]];
    app.obj.rect = r;
    overlay(pg);
  }, (m, cancelled) => {
    if (cancelled) { app.obj.rect = null; return overlay(pg); }
    if (r) send({ op: 'place', page: pg.i, index: o.index, rev, from: o.rect, dest: rectUser(p, r), label: hd ? 'Resize picture' : o.kind === 'text' ? 'Move text' : 'Move picture' });
    else if (o.kind === 'text') editObj(pg, o, rev);
  });
}
function editObj(pg, o, rev) {
  const p = page(pg.i), r = rectDisp(p, o.rect), q = ((p.rotate - (o.angle || 0)) % 360 + 360) % 360, st = {};
  const cur = { family: o.family, size: o.size, color: o.color, bold: !!o.bold, italic: !!o.italic };
  const el = h('input', { class: 'inline', spellcheck: 'false', 'aria-label': 'Page text' });
  el.value = o.text;
  const z = (v) => `calc(${v}px*var(--z))`;
  const sw = q > 45 && q < 135 || q > 225 && q < 315;
  const len = sw ? r[3] - r[1] : r[2] - r[0], own = measure(o.text, { ...cur });
  const lay = () => {
    // Match the original width while the look is unchanged, then follow the font.
    const f = Object.keys(st).length || !own ? 1 : clamp(len / own, 0.7, 1.4);
    const W = Math.max(measure(el.value, cur) * f + cur.size * 0.5, 24), H = cur.size * 1.2;
    let x, y;
    if (q < 1 || q > 359) { x = r[0]; y = r[3] - (o.base || cur.size * 0.22) - (BASE[cur.family] || 0.93) * cur.size; }
    else { const cx = (r[0] + r[2]) / 2, cy = (r[1] + r[3]) / 2, a = (q * Math.PI) / 180, d = (W - len) / 2; x = cx + Math.cos(a) * d - W / 2; y = cy + Math.sin(a) * d - H / 2; }
    el.style.cssText = `left:${z(x)};top:${z(y)};width:${z(W)};height:${z(H)};transform:rotate(${q}deg);font:${cur.italic ? 'italic ' : ''}${cur.bold ? 700 : 400} ${z(cur.size)}/1.2 ${FAMILY[cur.family] || 'QSans'};letter-spacing:${z(f === 1 ? 0 : (len - own) / Math.max(o.text.length, 1))};color:${cur.color};background:${lum(cur.color) > 0.75 ? '#5a6a64' : '#fff'};min-height:0;border-radius:0`;
  };
  el.addEventListener('input', lay);
  let stop = false;
  el.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') finishEdit();
    if (e.key === 'Escape') { stop = true; finishEdit(); }
    if (e.key === 'Enter' || e.key === 'Escape') e.stopPropagation();
  });
  app.editor = {
    obj: o, style: () => cur, el,
    update(patch) { Object.assign(cur, patch); Object.assign(st, patch); lay(); el.focus(); },
    async commit() {
      el.remove();
      app.obj = null;
      if (!stop && (el.value !== o.text || Object.keys(st).length)) {
        if (!el.value.trim()) await send({ op: 'drop', page: pg.i, index: o.index, rev, label: 'Delete text' });
        else await send({ op: 'text', page: pg.i, index: o.index, rev, text: el.value, style: st, label: 'Edit text' });
      }
      emit('sel');
    },
  };
  pg.html.append(el);
  lay();
  overlay(pg);
  el.focus({ preventScroll: true });
  emit('sel');
}
const lum = (c) => { const n = parseInt((c || '#000000').slice(1), 16); return ((n >> 16) * 0.3 + ((n >> 8) & 255) * 0.59 + (n & 255) * 0.11) / 255; };

// ---- Menus and keyboard helpers ---------------------------------------
let clip = [];
export function copySel() { clip = structuredClone(app.sel.map(annot).filter(Boolean)); return clip.length; }
export function pasteSel() {
  if (!clip.length || !app.tab) return false;
  const i = app.tab.page, p = page(i);
  clip = clip.map((a) => shift(p, { ...structuredClone(a), id: uid(), page: i }, 12, 12));
  put(structuredClone(clip), 'Paste');
  select(clip.map((a) => a.id));
  return true;
}
export function nudge(dx, dy) {
  const l = app.sel.map(annot).filter((a) => a && !quadType(a.type));
  if (l.length) put(l.map((a) => shift(page(a.page), a, dx, dy)), 'Move');
  return l.length;
}
export function deleteSel() {
  if (app.sel.length) return remove(app.sel.slice(), 'Delete');
  if (app.obj) { const o = app.obj; app.obj = null; send({ op: 'drop', page: o.page, index: o.o.index, rev: o.rev, label: o.o.kind === 'text' ? 'Delete text' : 'Delete picture' }); }
}
canvas.addEventListener('contextmenu', (e) => {
  if (typing(e.target)) return;
  e.preventDefault();
  if (!app.tab) return;
  const el = e.target.closest('.ann'), a = el && annot(el.dataset.id), T = app.tab.tsel;
  if (a) {
    if (!app.sel.includes(a.id)) select([a.id]);
    return popup(e.clientX, e.clientY, [
      a.type === 'text' && { icon: 'pencil-line', label: 'Edit text', run: () => editText(annot(a.id)) },
      a.type === 'link' && { icon: 'link', label: 'Open link', run: () => follow(a.uri, a.target ?? -1) },
      { icon: 'copy', label: 'Copy', key: show('mod+c'), run: copySel },
      { icon: 'files', label: 'Duplicate', key: label('duplicate'), run: () => { copySel(); pasteSel(); } }, null,
      { icon: 'trash-2', label: 'Delete', key: show('delete'), run: deleteSel }].filter((x) => x !== false));
  }
  popup(e.clientX, e.clientY, [
    T && { icon: 'copy', label: 'Copy text', key: show('mod+c'), run: () => copyText() },
    T && { icon: 'highlighter', label: 'Highlight', run: () => markSelection('highlight') }, T && null,
    { icon: 'copy', label: 'Paste', key: show('mod+v'), off: !clip.length, run: pasteSel },
    { icon: 'rotate-cw', label: 'Rotate this page', run: () => send({ op: 'rotate', pages: [pageAt(e.target)?.i ?? app.tab.page], deg: 90, label: 'Rotate page' }) },
    { icon: 'bookmark', label: 'Bookmark this page', run: () => emit('bookmark') },
  ].filter((x) => x !== undefined && x !== false && !(x === null && !T)));
});
