// The floating card with settings for the active tool or the selection.
import { $, h, s, icon, iconBtn, select as pick, fail, upload, settled } from './util.js';
import { app, on, emit, annot, put, setTool, send, savePrefs } from './app.js';
import { NAMES } from './annots.js';
import { STAMPS, refit, rasterise, isWrapped, editText, deleteSel, copySel, pasteSel, follow, placeImage } from './tools.js';
import { rectDisp, rectUser } from './geom.js';
import { pickPicture } from './files.js';
import { signaturePad, sigList, sigBlob } from './sigs.js';

const card = $('#props');
const PENS = ['#14231e', '#1b3f8b', '#1b7fd1', '#1f7a4d', '#c62828', '#e8710a', '#8e44ad'];
const LIGHT = ['#ffe14d', '#a6e36b', '#7fd8f0', '#ffb3c7', '#ffc37a', '#d3b8f5'];
const FILLS = ['', '#ffffff', '#fff3b0', '#d9f2d3', '#d6eafc', '#fbd9d5'];
const isMark = (t) => t === 'highlight' || t === 'marker';

const prop = (label, ...kids) => h('div', { class: 'prop' }, label && h('div', { class: 'lab' }, label), kids);
function swatches(list, val, onpick) {
  const wrap = h('div', { class: 'sw' });
  const mark = (v) => { let hit = false; for (const b of wrap.children) { const o = b.dataset.c === v; hit ||= o; b.classList.toggle('on', o); } custom.classList.toggle('on', !hit && !!v); };
  for (const c of list) wrap.append(h('button', { 'data-c': c, class: c ? '' : 'none', title: c || 'None', 'aria-label': c ? 'Colour ' + c : 'No colour', style: c ? `background:${c}` : '', onpointerdown: (e) => e.preventDefault(), onclick: () => { mark(c); onpick(c); } }));
  const inp = h('input', { type: 'color', 'aria-label': 'Other colour', value: /^#[0-9a-f]{6}$/i.test(val) ? val : '#000000' });
  inp.addEventListener('change', () => { mark(inp.value); onpick(inp.value); });
  const custom = h('label', { title: 'Other colour' }, inp);
  wrap.append(custom);
  mark(val);
  return wrap;
}
function slider(label, val, min, max, step, fmt, oninput) {
  const o = h('output', {}, fmt(val));
  const r = h('input', { type: 'range', min: String(min), max: String(max), step: String(step), 'aria-label': label });
  r.value = val;
  r.addEventListener('input', () => { o.textContent = fmt(+r.value); });
  r.addEventListener('change', () => oninput(+r.value));
  return h('div', { class: 'prop' }, h('label', {}, label, o), r);
}
const seg = (list, val, onpick, multi) => {
  const e = h('div', { class: 'seg' }, list.map(([v, l, ic]) => h('button', { class: (multi ? val[v] : v === val) ? 'on' : '', title: l, 'aria-label': l, onpointerdown: (x) => x.preventDefault(), onclick: (x) => {
    const b = x.currentTarget;
    if (multi) { b.classList.toggle('on'); onpick(v, b.classList.contains('on')); } else { [...e.children].forEach((k) => k.classList.toggle('on', k === b)); onpick(v); }
  } }, ic ? icon(ic) : l)));
  return e;
};
const px = (v) => `${v} pt`, pc = (v) => Math.round(v * 100) + '%';

function sizeBox(v, set) {
  const i = h('input', { type: 'number', min: '4', max: '300', step: '0.5', 'aria-label': 'Font size' });
  i.value = Math.round(v * 10) / 10;
  i.addEventListener('change', () => { const n = Math.max(4, Math.min(300, +i.value || 12)); i.value = n; set({ size: n }); });
  return i;
}
const textProps = (v, set, full) => [
  h('div', { class: 'two prop', style: 'grid-template-columns:1.7fr 1fr' }, pick([['sans', 'Sans'], ['serif', 'Serif'], ['mono', 'Mono']], v.family, (f) => set({ family: f })), sizeBox(v.size, set)),
  h('div', { class: 'prop', style: 'display:flex;gap:8px' }, seg([['bold', 'Bold', 'bold'], ['italic', 'Italic', 'italic']], v, (k, o) => set({ [k]: o }), true),
    full && h('div', { class: 'grow' }, seg([['left', 'Align left', 'align-left'], ['center', 'Centre', 'align-center'], ['right', 'Align right', 'align-right']], v.align || 'left', (a) => set({ align: a })))),
  prop('Text colour', swatches(PENS, v.color, (c) => set({ color: c }))),
  full && prop('Background', swatches(FILLS, v.fill || '', (c) => set({ fill: c }))),
];

// The settings that make sense for one kind of markup.
function body(type, v, set) {
  switch (type) {
    case 'highlight': return [prop('Colour', swatches(LIGHT, v.color, (c) => set({ color: c })))];
    case 'underline': case 'strike': case 'squiggly': return [prop('Colour', swatches(PENS, v.color, (c) => set({ color: c })))];
    case 'pen': case 'pencil': case 'marker': return [
      prop('Colour', swatches(isMark(type) ? LIGHT : PENS, v.color, (c) => set({ color: c }))),
      slider('Thickness', v.width, type === 'marker' ? 6 : 0.5, type === 'marker' ? 36 : 12, 0.5, px, (n) => set({ width: n })),
      slider('Opacity', v.opacity || 1, 0.1, 1, 0.05, pc, (n) => set({ opacity: n }))];
    case 'rect': case 'ellipse': case 'line': case 'arrow': return [
      prop('Line colour', swatches(PENS, v.color, (c) => set({ color: c }))),
      type === 'rect' || type === 'ellipse' ? prop('Fill', swatches(FILLS, v.fill || '', (c) => set({ fill: c }))) : null,
      slider('Thickness', v.width, 0.5, 12, 0.5, px, (n) => set({ width: n })),
      slider('Opacity', v.opacity || 1, 0.1, 1, 0.05, pc, (n) => set({ opacity: n })),
      prop('', seg([['', 'Solid'], ['1', 'Dashed']], v.dash ? '1' : '', (d) => set({ dash: !!d })))];
    case 'text': return textProps(v, set, true);
    case 'note': return [prop('Colour', swatches(LIGHT, v.color, (c) => set({ color: c })))];
    case 'mark': return [prop('Colour', swatches(PENS, v.color, (c) => set({ color: c }))), v.size && slider('Size', v.size, 6, 48, 1, px, (n) => set({ size: n }))];
    case 'stamp': {
      const own = h('input', { type: 'text', placeholder: 'Your own words', maxlength: '40', 'aria-label': 'Stamp text' });
      own.value = STAMPS.some(([t]) => t === v.text) ? '' : v.text;
      own.addEventListener('change', () => own.value.trim() && set({ text: own.value.trim() }));
      const grid = h('div', { class: 'stamps' }, STAMPS.map(([t, c]) => h('button', { class: t === v.text ? 'on' : '', style: `color:${c};border-color:${c}`, onclick: (e) => { [...grid.children].forEach((b) => b.classList.toggle('on', b === e.currentTarget)); own.value = ''; set({ text: t, color: c }); } }, t)));
      return [prop('', grid), prop('Custom', own), prop('Colour', swatches(PENS, v.color, (c) => set({ color: c })))];
    }
    case 'redact': {
      const lab = h('input', { type: 'text', placeholder: 'None', maxlength: '40', 'aria-label': 'Label on the box' });
      lab.value = v.text || '';
      lab.addEventListener('change', () => set({ text: lab.value }));
      return [prop('Box colour', swatches(['#000000', '#ffffff', '#6b7672', '#c62828'], v.fill || '#000000', (c) => set({ fill: c }))), prop('Text on the box', lab)];
    }
  }
  return [];
}

// A stroke in the colour, thickness and opacity that will be used.
function sample(type, v) {
  const line = type === 'line' || type === 'arrow' || type === 'rect' || type === 'ellipse';
  if (!line && !['pen', 'pencil', 'marker'].includes(type)) return null;
  return s('svg', { class: 'stroke', viewBox: '0 0 252 54', 'aria-hidden': 'true' }, s('path', { d: line ? 'M24 27H228' : 'M24 34C52 6 74 6 88 27s32 20 50 0 34-19 48 0 26 12 42-5', fill: 'none', stroke: v.color, 'stroke-width': v.width * 1.3, 'stroke-opacity': v.opacity || 1, 'stroke-linecap': 'round', 'stroke-dasharray': v.dash ? `${v.width * 4} ${v.width * 3.4}` : null }));
}

const HINT = {
  highlight: 'Drag across text. On scans, drag a box.', underline: 'Drag across the text to underline.', strike: 'Drag across the text to cross out.', squiggly: 'Drag across the text to mark.',
  pen: 'Draw on the page. Hold Shift for a straight line.', pencil: 'Sketch on the page. Lines swell and taper like graphite.', marker: 'Draw freely over anything.',
  rect: 'Drag to draw. Hold Shift for a square.', ellipse: 'Drag to draw. Hold Shift for a circle.', line: 'Drag to draw. Hold Shift to snap the angle.', arrow: 'Drag towards what you are pointing at.',
  text: 'Click where the text should start.', note: 'Click where the note belongs.', stamp: 'Pick a stamp, then click the page.', mark: 'Click to place it.', redact: 'Drag across text or an area. Nothing is removed until you choose Apply.',
};

const render = settled(() => {
  card.replaceChildren();
  if (!app.tab || app.mode === 'pages') return;
  if (app.editor) {
    if (app.editor.obj) {
      const o = app.editor.obj, v = app.editor.style();
      card.append(h('h3', {}, 'Page text'), ...textProps(v, (p) => app.editor.update(p)).filter(Boolean),
        h('div', { class: 'prop' }, h('small', { style: 'color:var(--dim)' }, o.font ? `Set in ${o.font.replace(/^[A-Z]{6}\+/, '')}. ` : '', 'Press Enter to apply, Esc to cancel.')));
    } else card.append(h('h3', {}, 'Text box'), ...textProps(app.editor.annot(), (p) => { app.editor.update(p); setTool('text', p); }, true).filter(Boolean));
    return;
  }
  if (app.obj) return objCard();
  const sel = app.sel.map(annot).filter(Boolean);
  if (sel.length) return selCard(sel);
  const T = app.tool === 'arrow' ? 'arrow' : app.tool.startsWith('mark') && app.tool !== 'marker' ? 'mark' : app.tool;
  if (T === 'signature') return sigCard();
  if (!app.tools[T]) return;
  const name = T === 'arrow' ? 'Arrow' : NAMES[T][0];
  card.append(h('h3', {}, name), h('p', { class: 'prop', style: 'color:var(--dim);font-size:13px' }, HINT[T]), sample(T, app.tools[T]) || '', ...body(T, app.tools[T], (p) => setTool(T, p)).filter(Boolean));
});

function objCard() {
  const o = app.obj;
  if (o.o.kind !== 'image') return;
  card.append(h('h3', {}, 'Picture', iconBtn('trash-2', 'Delete', deleteSel)),
    h('button', { class: 'btn', onclick: async () => { const b = await pickPicture().catch(fail); if (b) send({ op: 'replaceImage', page: o.page, index: o.o.index, rev: o.rev, blob: await upload(b.blob), label: 'Replace picture' }); } }, icon('replace'), 'Replace'));
}

function selCard(sel) {
  const a = sel[0], one = sel.length === 1;
  const tools = [
    one && a.type === 'text' && iconBtn('pencil-line', 'Edit text', () => editText(annot(a.id))),
    one && ['text', 'image', 'stamp'].includes(a.type) && iconBtn('rotate-cw', 'Rotate', () => rotate(annot(a.id))),
    !a.quads && iconBtn('copy', 'Duplicate', () => { copySel(); pasteSel(); }),
    iconBtn('trash-2', 'Delete', deleteSel)];
  card.append(h('h3', {}, one ? (a.arrow ? 'Arrow' : NAMES[a.type][0]) : `${sel.length} items`, h('span', {}, tools)));
  if (!one) return;
  const key = a.type === 'line' && a.arrow ? 'arrow' : a.type;
  const set = async (p) => {
    const n = { ...annot(a.id), ...p };
    if (n.type === 'text' && ('family' in p || 'size' in p || 'bold' in p || 'italic' in p)) refit(n, isWrapped(annot(a.id)));
    if (n.type === 'text') await rasterise(n).catch(fail);
    if (app.tools[key]) setTool(key, p);
    put(n, 'Change ' + NAMES[a.type][0].toLowerCase());
  };
  card.append(...body(a.type === 'line' ? key : a.type, a, set).filter(Boolean));
  if (a.type === 'link') card.append(prop('Goes to', h('p', { style: 'overflow-wrap:anywhere' }, a.uri || `Page ${(a.target ?? 0) + 1}`)), h('div', { style: 'display:flex;gap:8px' }, h('button', { class: 'btn', onclick: () => emit('editlink', annot(a.id)) }, 'Change'), h('button', { class: 'btn', onclick: () => follow(a.uri, a.target ?? -1) }, 'Open')));
  else if (a.type !== 'redact') {
    const n = h('textarea', { placeholder: 'Write a comment', 'aria-label': 'Comment', id: 'noteBox' });
    n.value = a.note || '';
    n.addEventListener('change', () => put({ ...annot(a.id), note: n.value }, 'Comment'));
    card.append(prop(a.author ? `Comment by ${a.author}` : 'Comment', n));
  }
}
function rotate(a) {
  const p = app.tab.v.pages[a.page], r = rectDisp(p, a.rect), cx = (r[0] + r[2]) / 2, cy = (r[1] + r[3]) / 2, w = (r[3] - r[1]) / 2, hh = (r[2] - r[0]) / 2;
  put({ ...a, rot: ((a.rot || 0) + 270) % 360, rect: rectUser(p, [cx - w, cy - hh, cx + w, cy + hh]) }, 'Rotate');
}

function sigCard() {
  const list = sigList(), box = h('div', { class: 'sigs' });
  card.append(h('h3', {}, 'Your signatures'));
  if (!list.length) card.append(h('p', { class: 'prop', style: 'color:var(--dim);font-size:13px' }, 'Draw, type or upload your signature once, then reuse it anywhere.'));
  for (const x of list) box.append(h('div', { role: 'button', tabindex: '0', title: 'Place on this page', onclick: () => sigBlob(x).then((b) => placeImage(b)) , onkeydown: (e) => e.key === 'Enter' && e.currentTarget.click() },
    h('img', { src: x.png, alt: x.kind === 'initials' ? 'Your initials' : 'Your signature', draggable: 'false' }),
    iconBtn('x', 'Forget this signature', async (e) => { e.stopPropagation(); await savePrefs({ sigs: list.filter((y) => y !== x) }); render(); })));
  if (list.length) card.append(h('div', { class: 'prop' }, box));
  card.append(h('button', { class: 'btn', onclick: async () => { const x = await signaturePad(); if (x) placeImage(await sigBlob(x)); else render(); } }, icon('plus'), 'New signature'));
}

for (const ev of ['tool', 'sel', 'tab', 'view', 'annots']) on(ev, () => { if (ev !== 'annots' && ev !== 'view' || !card.contains(document.activeElement) || !app.sel.length) render(); });
on('sigs', render);
on('ink', (k) => { const n = k === app.tool && sample(k, app.tools[k]); if (n) card.querySelector('.stroke')?.replaceWith(n); });
on('focusnote', () => $('#noteBox')?.focus());
