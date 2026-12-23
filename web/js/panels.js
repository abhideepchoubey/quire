// The side panel: pages, bookmarks, comments, search, signatures.
import { $, h, s, icon, iconBtn, api, ago, debounce, dialog, field, popup, plural, fail, uid, settled } from './util.js';
import { app, on, emit, send, select, remove, savePrefs, assetURL, pickTool, put } from './app.js';
import { goTo } from './view.js';
import { draw, NAMES } from './annots.js';
import { userMatrix, bounds } from './geom.js';
import { pageOp } from './organize.js';
import { show } from './keys.js';


const side = $('#side');
const HEADS = [['pages', 'Pages', 'files'], ['bookmarks', 'Bookmarks', 'bookmark'], ['comments', 'Comments', 'message-square'], ['search', 'Search', 'search'], ['signatures', 'Signatures', 'badge-check']];
let list, heads, seen;

// A small live picture of a page with its markup on top.
export function thumb(i, w) {
  const t = app.tab, p = t.v.pages[i], hgt = (w * p.h) / p.w;
  const ph = h('div', { class: 'ph', style: `width:${w}px;height:${hgt}px`, 'data-w': w });
  const img = h('img', { alt: '', draggable: 'false', loading: 'lazy', src: `/api/doc/${t.id}/page/${i}/image?w=${Math.round(w * Math.min(2, devicePixelRatio || 1))}&rev=${t.v.rev}` });
  ph.append(img, marks(i));
  return ph;
}
function marks(i) {
  const p = app.tab.v.pages[i], g = s('g', { transform: userMatrix(p) });
  for (const a of app.tab.annots) if (a.page === i) g.append(draw(a, assetURL));
  return s('svg', { viewBox: `0 0 ${p.w} ${p.h}` }, g);
}
export function refreshMarks(root, set) {
  root.querySelectorAll('[data-page]').forEach((e) => { const i = +e.dataset.page; if (!set || set.has(i)) e.querySelector('svg:not(.ic)')?.replaceWith(marks(i)); });
}

export function openPanel(k) {
  if (k) app.side = k;
  app.sideOpen = true;
  render();
  emit('chrome'); emit('hits');
  if (k === 'search') side.querySelector('input')?.select();
}
export function toggle() { app.sideOpen = !app.sideOpen; savePrefs({ sideOpen: app.sideOpen }); render(); emit('chrome'); emit('hits'); }

function render() {
  side.classList.toggle('shut', !app.sideOpen);
  if (!app.sideOpen || !app.tab) return side.replaceChildren();
  heads = h('div', { class: 'heads', role: 'tablist' }, HEADS.map(([k, l, ic]) => h('button', { role: 'tab', class: k === app.side ? 'on' : '', 'aria-selected': String(k === app.side), title: l, 'aria-label': l, onclick: () => openPanel(k) }, icon(ic))));
  list = h('div', { class: 'list' });
  side.replaceChildren(heads, list);
  seen?.disconnect();
  ({ pages, bookmarks, comments, search, signatures })[app.side]();
}

function pages() {
  const t = app.tab, make = (i) => h('button', { class: 'thumb' + (i === t.page ? ' on' : ''), 'data-page': i, onclick: () => goTo(i) }, h('div', { class: 'ph', style: `width:132px;height:${(132 * t.v.pages[i].h) / t.v.pages[i].w}px` }), String(i + 1));
  const all = t.v.pages.map((_, i) => make(i));
  list.append(...all);
  seen = new IntersectionObserver((es) => es.forEach((e) => { if (!e.isIntersecting) return; seen.unobserve(e.target); e.target.firstChild.replaceWith(thumb(+e.target.dataset.page, 132)); }), { root: list, rootMargin: '400px' });
  const menu = (e) => {
    const b = e.target.closest('.thumb');
    if (!b) return;
    e.preventDefault();
    const i = +b.dataset.page;
    popup(e.clientX, e.clientY, [{ icon: 'rotate-cw', label: 'Rotate right', run: () => pageOp('rotate', [i]) }, { icon: 'rotate-ccw', label: 'Rotate left', run: () => pageOp('rotateLeft', [i]) }, { icon: 'copy', label: 'Duplicate', run: () => pageOp('duplicate', [i]) }, null,
      { icon: 'trash-2', label: `Delete page ${i + 1}`, key: show('delete'), off: t.v.pages.length < 2, run: () => pageOp('delete', [i]) }]);
  };
  const bin = (e) => { const x = e.target.closest('.bin'); if (x) { e.stopPropagation(); pageOp('delete', [+x.parentNode.dataset.page]); } };
  all.forEach((e) => {
    seen.observe(e);
    e.addEventListener('contextmenu', menu);
    e.addEventListener('keydown', (k) => { if (k.key === 'Delete' || k.key === 'Backspace') { k.preventDefault(); k.stopPropagation(); pageOp('delete', [+e.dataset.page]); } });
    if (t.v.pages.length > 1) { const x = h('span', { class: 'bin', title: 'Delete this page' }, icon('trash-2')); e.append(x); x.addEventListener('click', bin); }
  });
  all[t.page]?.scrollIntoView({ block: 'nearest' });
}
on('page', () => {
  if (app.side !== 'pages' || !app.sideOpen || !list) return;
  list.querySelectorAll('.thumb').forEach((e, i) => { e.classList.toggle('on', i === app.tab.page); if (i === app.tab.page) e.scrollIntoView({ block: 'nearest' }); });
});

// ---- Bookmarks
const clone = (l) => (l || []).map((b) => ({ title: b.title, page: b.page, kids: clone(b.kids) }));
const saveTree = (tree, label) => send({ op: 'outline', tree, label });
function bookmarks() {
  const tree = clone(app.tab.v.outline);
  list.append(h('div', { class: 'sideHead' }, 'Bookmarks', iconBtn('plus', 'Bookmark this page', addBookmark)));
  if (!tree.length) return list.append(h('div', { class: 'empty' }, icon('bookmark'), 'No bookmarks yet. Add one for the page you are on.'));
  const walk = (l, depth) => l.forEach((b, i) => {
    list.append(h('div', { class: 'row', role: 'button', tabindex: '0', style: `padding-left:${8 + depth * 14}px`, onclick: () => b.page >= 0 && goTo(b.page), onkeydown: (e) => e.key === 'Enter' && e.target === e.currentTarget && b.page >= 0 && goTo(b.page) }, icon('bookmark'), h('p', {}, b.title),
      h('span', { class: 'act' }, iconBtn('ellipsis', 'Bookmark options', (e) => { e.stopPropagation(); const r = e.currentTarget.getBoundingClientRect(); popup(r.left, r.bottom, [
        { icon: 'pencil-line', label: 'Rename', run: async () => { const n = await ask('Rename bookmark', b.title); if (n) { b.title = n; saveTree(tree, 'Rename bookmark'); } } },
        { icon: 'file-text', label: 'Point to current page', run: () => { b.page = app.tab.page; saveTree(tree, 'Move bookmark'); } },
        { icon: 'chevron-up', label: 'Move up', off: i === 0, run: () => { l.splice(i - 1, 0, l.splice(i, 1)[0]); saveTree(tree, 'Move bookmark'); } },
        { icon: 'chevron-right', label: 'Nest under the one above', off: i === 0, run: () => { l[i - 1].kids.push(l.splice(i, 1)[0]); saveTree(tree, 'Move bookmark'); } }, null,
        { icon: 'trash-2', label: 'Delete', run: () => { l.splice(i, 1); saveTree(tree, 'Delete bookmark'); } }]); }))));
    walk(b.kids, depth + 1);
  });
  walk(tree, 0);
}
const ask = (title, val) => { const i = h('input', { type: 'text', maxlength: '200' }); i.value = val; return dialog(title, null, () => ({ body: field('Title', i), actions: [{ label: 'Cancel' }, { label: 'Save', kind: 'pri', run: () => { if (!i.value.trim()) throw new Error('Enter a title'); return i.value.trim(); } }] })); };
export async function addBookmark() {
  const p = app.tab.page, n = await ask('Bookmark this page', `Page ${p + 1}`);
  if (!n) return;
  const tree = clone(app.tab.v.outline);
  let k = tree.findIndex((b) => b.page > p);
  tree.splice(k < 0 ? tree.length : k, 0, { title: n, page: p, kids: [] });
  await saveTree(tree, 'Add bookmark');
  openPanel('bookmarks');
}

// ---- Comments
function comments() {
  const l = app.tab.annots.filter((a) => a.type !== 'link').slice().sort((a, b) => a.page - b.page || bounds(b)[3] - bounds(a)[3]);
  if (!l.length) return list.append(h('div', { class: 'empty' }, icon('message-square'), 'Highlights, notes and drawings show up here.'));
  let last = -1;
  for (const a of l) {
    if (a.page !== last) { last = a.page; list.append(h('div', { class: 'pageLbl' }, `Page ${a.page + 1}`)); }
    const go = () => { if (app.tool !== 'select') pickTool('select').then(() => select([a.id])); else select([a.id]); goTo(a.page, bounds(a)); };
    list.append(h('div', { class: 'row' + (app.sel.includes(a.id) ? ' on' : ''), role: 'button', tabindex: '0', 'data-ann': a.id, onclick: go, onkeydown: (e) => e.key === 'Enter' && go() }, icon(a.arrow ? 'move-up-right' : a.kind === 'cross' ? 'x' : NAMES[a.type][1]), h('div', {}, h('p', {}, a.note || a.text || NAMES[a.type][0]), h('small', {}, [a.author, a.modified && ago(a.modified)].filter(Boolean).join(', '))),
      h('span', { class: 'act' }, iconBtn('trash-2', 'Delete', (e) => { e.stopPropagation(); remove([a.id]); }))));
  }
}

// ---- Search
let q = '', opts = { case: false, word: false }, ctl;
const run = debounce(async () => {
  const t = app.tab;
  ctl?.abort(); ctl = new AbortController();
  if (!t) return;
  if (!q.trim()) { t.search = null; results(); emit('hits'); return; }
  try {
    const rev = t.v.rev, hits = await api(`doc/${t.id}/search?` + new URLSearchParams({ q, case: opts.case ? 1 : '', word: opts.word ? 1 : '' }), undefined, { signal: ctl.signal });
    t.search = { hits, at: 0, rev, q };
    results(); emit('hits');
    if (hits.length) step(0);
  } catch (e) { fail(e); }
}, 180);
export function step(d) {
  const r = app.tab?.search;
  if (!r?.hits.length) return;
  r.at = (r.at + d + r.hits.length) % r.hits.length;
  const x = r.hits[r.at], u = x.quads[0];
  if (u) goTo(x.page, [u[4], u[5], u[2], u[3]]);
  list?.querySelectorAll('.res').forEach((e, i) => { e.classList.toggle('on', i === r.at); if (i === r.at) e.scrollIntoView({ block: 'nearest' }); });
  emit('hits');
}
let out;
function search() {
  const i = h('input', { type: 'text', placeholder: 'Find in document', 'aria-label': 'Find in document' });
  i.value = q;
  i.addEventListener('input', () => { q = i.value; run(); });
  i.addEventListener('keydown', (e) => { if (e.key === 'Enter') step(e.shiftKey ? -1 : 1); });
  const tog = (k, l) => h('label', { class: 'ck' }, h('input', { type: 'checkbox', checked: opts[k], onchange: (e) => { opts[k] = e.target.checked; run(); } }), h('span', {}, l));
  out = h('div');
  list.append(i, h('div', { style: 'margin:8px 2px 4px' }, tog('case', 'Match capitals'), tog('word', 'Whole words')), out);
  results();
  if (q && app.tab.search?.rev !== app.tab.v.rev) run();
}
function results() {
  if (!out?.isConnected) return;
  const r = app.tab.search;
  out.replaceChildren();
  if (!r) return;
  if (!r.hits.length) return out.append(h('div', { class: 'empty' }, icon('search'), `No matches for “${r.q}”. If this is a scan, run text recognition first.`));
  out.append(h('div', { class: 'sideHead', style: 'margin-top:8px' }, r.hits.length >= 2000 ? 'First 2000 matches' : plural(r.hits.length, 'match').replace('matchs', 'matches'), h('span', {}, iconBtn('chevron-up', 'Previous', () => step(-1)), iconBtn('chevron-down', 'Next', () => step(1)))));
  r.hits.slice(0, 400).forEach((x, k) => { const c = [...x.text]; out.append(h('button', { class: 'row res' + (k === r.at ? ' on' : ''), onclick: () => { r.at = k; step(0); } }, h('div', {}, h('p', {}, c.slice(0, x.at).join(''), h('mark', {}, c.slice(x.at, x.at + x.len).join('')), c.slice(x.at + x.len).join('')), h('small', {}, `Page ${x.page + 1}`)))); });
  if (app.mode === 'protect' && !app.tab.v.security.restricted) out.prepend(h('button', { class: 'btn', style: 'width:100%;justify-content:center;margin-top:8px', onclick: () => markHits(r.hits) }, icon('eye-off'), `Mark all ${r.hits.length} for redaction`));
}
export function markHits(hits) {
  const o = app.tools.redact, made = hits.flatMap((x) => x.quads.map((u) => ({ id: uid(), page: x.page, type: 'redact', fill: o.fill, text: o.text, rect: [Math.min(u[0], u[2], u[4], u[6]) - 0.6, Math.min(u[1], u[3], u[5], u[7]), Math.max(u[0], u[2], u[4], u[6]) + 0.6, Math.max(u[1], u[3], u[5], u[7])] })));
  return put(made, 'Mark for redaction');
}

// ---- Signatures
export function sigWord(x, stale) {
  if (stale) return ['shield-alert', 'Changed since signing', 'warn'];
  if (!x.valid) return ['shield-x', 'Not valid', 'bad'];
  if (!x.covers) return ['shield-alert', 'Valid, but the document was added to afterwards', 'warn'];
  if (x.trusted) return ['shield-check', x.own ? 'Valid, signed with your own ID' : 'Valid and trusted', 'good'];
  return ['shield-check', 'Unchanged since signing, signer not verified', 'warn'];
}
function signatures() {
  const v = app.tab.v;
  if (!v.signatures?.length) return list.append(h('div', { class: 'empty' }, icon('badge-check'), 'This document has no digital signatures.'));
  for (const x of v.signatures) {
    const [ic, word, k] = sigWord(x, v.sigsStale);
    list.append(h('div', { class: 'row', style: 'cursor:default' }, h('span', { style: `color:var(--${k === 'bad' ? 'danger' : k === 'good' ? 'accent' : 'dim'})` }, icon(ic)), h('div', {}, h('p', {}, h('b', {}, x.name || 'Unknown signer')), h('p', {}, word),
      h('small', {}, x.time && new Date(x.time).toLocaleString(), x.stamped && ' (time stamped)'), x.issuer && x.issuer !== x.name && h('small', {}, 'Issued by ' + x.issuer), x.reason && h('small', {}, x.reason), x.location && h('small', {}, x.location), (x.problems || []).map((p) => h('small', { style: 'color:var(--danger)' }, p)))));
  }
}

const upd = debounce(() => { if (app.sideOpen && app.tab && app.side === 'pages') refreshMarks(list); }, 250);
on('tab', render);
const redraw = settled(() => { const top = list?.scrollTop; render(); if (list) list.scrollTop = top; });
on('view', ({ rev }) => { if (rev || app.side === 'signatures' || app.side === 'comments') { if (!(app.side === 'search' && side.contains(document.activeElement))) redraw(); else run(); } else upd(); });
on('annots', () => { if (app.side === 'comments' && app.sideOpen) redraw(); else upd(); });
on('sel', () => { if (app.side === 'comments') list?.querySelectorAll('[data-ann]').forEach((e) => { const o = app.sel.includes(e.dataset.ann); e.classList.toggle('on', o); if (o) e.scrollIntoView({ block: 'nearest' }); }); });
on('tool', () => app.side === 'search' && results());
on('panel', openPanel);
on('bookmark', addBookmark);
