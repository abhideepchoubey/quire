// Application state and the conversation with the server.
import { api, fail, toast, busy, debounce } from './util.js';

const defaults = {
  highlight: { color: '#ffe14d' }, underline: { color: '#1f7a4d' }, strike: { color: '#c62828' }, squiggly: { color: '#c62828' },
  pen: { color: '#1b3f8b', width: 2, opacity: 1 }, pencil: { color: '#3c4043', width: 2.2, opacity: 0.85 }, marker: { color: '#a6e36b', width: 14, opacity: 1 },
  rect: { color: '#c62828', width: 1.5, fill: '', opacity: 1, dash: false }, ellipse: { color: '#c62828', width: 1.5, fill: '', opacity: 1, dash: false },
  line: { color: '#c62828', width: 1.5, opacity: 1, dash: false }, arrow: { color: '#c62828', width: 1.8, opacity: 1, dash: false },
  text: { color: '#14231e', family: 'sans', size: 12, bold: false, italic: false, align: 'left', fill: '', opacity: 1 },
  note: { color: '#ffd84d' }, stamp: { text: 'APPROVED', color: '#1f7a4d', opacity: 1 }, mark: { color: '#14231e', size: 14 },
  redact: { fill: '#000000', text: '' },
};

export const app = {
  tabs: [], tab: null, start: null, prefs: { recent: [] }, tools: {},
  mode: 'view', tool: 'select', sel: [], obj: null, editor: null, side: 'pages', sideOpen: true, ocr: null,
};
const subs = {};
export const on = (ev, fn) => (subs[ev] ||= []).push(fn);
export const emit = (ev, a) => (subs[ev] || []).forEach((f) => f(a));

export function loadPrefs(p) {
  app.prefs = p;
  for (const k in defaults) app.tools[k] = { ...defaults[k], ...(p.tools?.[k] || {}) };
  app.sideOpen = p.sideOpen !== false;
}
export const savePrefs = (patch) => { Object.assign(app.prefs, patch); return api('prefs', patch, { method: 'PUT' }).catch(fail); };
const saveTools = debounce(() => savePrefs({ tools: app.tools }), 600);
export function setTool(k, patch) { Object.assign(app.tools[k], patch); saveTools(); emit('ink', k); }

export function addTab(v) {
  let t = app.tabs.find((x) => x.id === v.id);
  if (!t) {
    t = { id: v.id, v, annots: v.annots, chain: Promise.resolve(), pending: 0, fit: 'width', zoom: 1, top: 0, page: 0, text: new Map(), objs: new Map(), links: new Map(), search: null };
    app.tabs.push(t);
  } else adopt(t, v);
  show(t);
  return t;
}
export async function show(t) {
  if (t === app.tab) { emit('home', !t); return; }
  await finishEdit();
  if (app.tab) emit('leave', app.tab);
  app.tab = t; app.sel = []; app.obj = null;
  if (['crop', 'cert', 'signature', 'image'].includes(app.tool)) app.tool = 'select';
  emit('home', !t);
  emit('tab');
}
export async function closeTab(t) {
  await api('doc/' + t.id, undefined, { method: 'DELETE' }).catch(fail);
  const i = app.tabs.indexOf(t);
  app.tabs.splice(i, 1);
  if (t === app.tab) { app.tab = undefined; await show(app.tabs[Math.min(i, app.tabs.length - 1)] || null); } else emit('chrome');
}

export function adopt(t, v) {
  const old = t.v;
  t.v = v;
  if (!t.pending) t.annots = v.annots;
  if (v.rev !== old.rev) { t.text.clear(); t.objs.clear(); t.links.clear(); if (t === app.tab) app.obj = null; }
  if (t !== app.tab) return emit('chrome');
  app.sel = app.sel.filter((id) => t.annots.some((a) => a.id === id));
  emit('view', { rev: v.rev !== old.rev, old });
}

export async function finishEdit() { const e = app.editor; if (e) { app.editor = null; await e.commit(); } }

// All changes go through one queue per document so they arrive in order.
export function send(op, opt = {}) {
  const t = opt.tab || app.tab;
  if (!t) return Promise.resolve();
  if (t.v.security.restricted && !['undo', 'redo'].includes(op.op)) { emit('restricted'); return Promise.resolve(); }
  t.pending++;
  const run = async () => {
    try {
      const v = await (opt.busy ? busy(opt.busy, () => api(`doc/${t.id}/do`, typeof op === 'function' ? op() : op)) : api(`doc/${t.id}/do`, op));
      t.pending--;
      adopt(t, v);
      if (v.message) toast(v.message);
      return v;
    } catch (e) {
      t.pending--;
      const v = await api('doc/' + t.id).catch(() => null);
      if (v) adopt(t, v);
      if (e.code === 'restricted') emit('restricted'); else if (opt.throw) throw e; else fail(e);
    }
  };
  const p = t.chain.then(run);
  t.chain = p.catch(() => {});
  return p;
}

export const annot = (id) => app.tab?.annots.find((a) => a.id === id);
export function put(list, label) {
  const t = app.tab;
  if (t.v.security.restricted) { emit('restricted'); return Promise.resolve(); }
  list = [].concat(list);
  const next = t.annots.slice();
  for (const a of list) {
    if (!a.author && app.prefs.author) a.author = app.prefs.author;
    const i = next.findIndex((x) => x.id === a.id);
    if (i < 0) next.push(a); else next[i] = a;
  }
  t.annots = next;
  emit('annots', new Set(list.map((a) => a.page)));
  return send({ op: 'annots', put: list, label });
}
export function remove(ids, label) {
  const t = app.tab;
  if (!ids.length) return;
  if (t.v.security.restricted) return emit('restricted');
  const pages = new Set(t.annots.filter((a) => ids.includes(a.id)).map((a) => a.page));
  t.annots = t.annots.filter((a) => !ids.includes(a.id));
  app.sel = app.sel.filter((i) => !ids.includes(i));
  emit('annots', pages);
  emit('sel');
  return send({ op: 'annots', remove: ids, label: label || 'Delete' });
}
export function select(ids) { app.sel = ids; app.obj = null; emit('sel'); }
export async function setToolbar(mode, tool) {
  await finishEdit();
  if (mode) app.mode = mode;
  if (tool) app.tool = tool;
  app.sel = []; app.obj = null;
  emit('tool');
}
export const pickTool = (tool) => setToolbar(null, tool);

const cached = (map, n, path) => {
  const t = app.tab, rev = t.v.rev;
  if (!t[map].has(n)) {
    const p = api(`doc/${t.id}/page/${n}/${path}?rev=${rev}`);
    t[map].set(n, p);
    p.then((v) => { p.now = v; }, () => { if (t[map].get(n) === p) t[map].delete(n); });
  }
  return t[map].get(n);
};
export const pageText = (n) => cached('text', n, 'text');
export const pageObjs = (n) => cached('objs', n, 'objects');
export const pageLinks = (n) => cached('links', n, 'links');
export const assetURL = (id) => `/api/doc/${app.tab.id}/asset/${id}`;
