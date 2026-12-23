// Small DOM and network helpers.
export const $ = (s, r = document) => r.querySelector(s);
const NS = 'http://www.w3.org/2000/svg';

export function h(tag, props = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (k === 'class') e.className = v;
    else if (k === 'style' && typeof v === 'object') Object.assign(e.style, v);
    else if (k in e && k !== 'list' && typeof v !== 'string') e[k] = v;
    else e.setAttribute(k, v);
  }
  add(e, kids);
  return e;
}
function add(e, kids) {
  for (const k of kids.flat(Infinity)) if (k != null && k !== false) e.append(k);
}
export function s(tag, attrs = {}, ...kids) {
  const e = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs)) if (v != null) k === 'text' ? (e.textContent = v) : e.setAttribute(k, v);
  add(e, kids);
  return e;
}
export function icon(name) {
  const e = s('svg', { class: 'ic', 'aria-hidden': 'true' });
  e.append(s('use', { href: `img/icons.svg#${name}` }));
  return e;
}
export const iconBtn = (name, title, onclick, props = {}) =>
  h('button', { class: 'iconb', title, 'aria-label': title, onclick, ...props }, icon(name));

export async function api(path, body, opt = {}) {
  const r = await fetch('/api/' + path, {
    method: opt.method || (body === undefined ? 'GET' : 'POST'),
    body: body === undefined ? undefined : body instanceof Blob || body instanceof ArrayBuffer ? body : JSON.stringify(body),
    signal: opt.signal,
  });
  const j = await r.json().catch(() => ({ error: 'Quire did not answer. Please try again.' }));
  if (!r.ok) throw Object.assign(new Error(sentence(j.error)), { code: j.code });
  return j;
}
const sentence = (t) => (t ? t[0].toUpperCase() + t.slice(1) : 'Something went wrong');

export async function upload(blob) {
  return (await api('blob', blob instanceof Blob ? blob : new Blob([blob]))).blob;
}
export const blobFromPath = async (p) => (await api('blob?path=' + encodeURIComponent(p), {})).blob;

export function toast(msg, bad) {
  const t = h('div', { class: 'toast' + (bad ? ' bad' : '') }, msg);
  $('#toasts').append(t);
  setTimeout(() => t.remove(), bad ? 6500 : Math.max(3200, msg.length * 60));
}
export const fail = (e) => { if (e?.name !== 'AbortError') toast(e.message || String(e), true); };

let busyN = 0;
export async function busy(label, fn) {
  busyN++;
  const b = $('#busy');
  const t = setTimeout(() => { b.lastElementChild.textContent = label; b.classList.add('on'); }, 250);
  try { return await fn(); } finally {
    clearTimeout(t);
    if (!--busyN) b.classList.remove('on');
  }
}
export const uid = () => Array.from(crypto.getRandomValues(new Uint8Array(8)), (b) => b.toString(16).padStart(2, '0')).join('');
export const clamp = (v, a, b) => Math.max(a, Math.min(b, v));
export const debounce = (fn, ms) => { let t; return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); }; };
export const stem = (n) => (n || 'Untitled').replace(/\.pdf$/i, '');
export const dirOf = (p) => (p && p.includes('/') ? p.slice(0, p.lastIndexOf('/') + 1) : '');
export const plural = (n, w) => `${n} ${w}${n === 1 ? '' : 's'}`;
export function ago(t) {
  const m = (Date.now() - new Date(t)) / 6e4;
  if (m < 1) return 'Just now';
  if (m < 60) return `${Math.round(m)} min ago`;
  if (m < 1440) return plural(Math.round(m / 60), 'hour') + ' ago';
  if (m < 10080) return plural(Math.round(m / 1440), 'day') + ' ago';
  return new Date(t).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });
}

// "1-3, 7" -> [0,1,2,6]; empty means all pages.
export function parsePages(t, count) {
  t = t.trim();
  if (!t) return Array.from({ length: count }, (_, i) => i);
  const out = [];
  for (const part of t.split(/[,;\s]+/).filter(Boolean)) {
    const m = part.match(/^(\d+)(?:[-–](\d+)?)?$/);
    if (!m) throw new Error(`“${part}” is not a page range. Try 1-3, 7`);
    const a = +m[1], b = part.match(/[-–]/) ? +(m[2] || count) : a;
    if (a < 1 || b > count || a > b) throw new Error(`This document has pages 1 to ${count}`);
    for (let i = a; i <= b; i++) out.push(i - 1);
  }
  return out;
}

export function popup(x, y, items) {
  document.querySelectorAll('.menu').forEach((m) => m.remove());
  const m = h('div', { class: 'menu', role: 'menu' });
  const close = () => { m.remove(); removeEventListener('pointerdown', out, true); removeEventListener('keydown', key, true); };
  const out = (e) => { if (!m.contains(e.target)) close(); };
  const key = (e) => {
    const b = [...m.querySelectorAll('button:not(:disabled)')], i = b.indexOf(document.activeElement);
    if (e.key === 'Escape') { close(); e.stopPropagation(); }
    else if (e.key === 'ArrowDown') { b[(i + 1) % b.length].focus(); e.preventDefault(); e.stopPropagation(); }
    else if (e.key === 'ArrowUp') { b[(i - 1 + b.length) % b.length].focus(); e.preventDefault(); e.stopPropagation(); }
  };
  for (const it of items) {
    if (!it) { m.append(h('hr')); continue; }
    m.append(h('button', { role: 'menuitem', disabled: !!it.off, onclick: () => { close(); it.run(); } }, icon(it.icon), it.label, it.key && h('kbd', {}, it.key)));
  }
  document.body.append(m);
  const r = m.getBoundingClientRect();
  m.style.left = clamp(x, 6, innerWidth - r.width - 6) + 'px';
  m.style.top = clamp(y, 6, innerHeight - r.height - 6) + 'px';
  addEventListener('pointerdown', out, true);
  addEventListener('keydown', key, true);
}

// Modal dialog. build(close) returns {body, actions}. Resolves with close(v).
export function dialog(title, sub, build, wide) {
  return new Promise((done) => {
    let val;
    const err = h('span', { class: 'err', role: 'alert' });
    const d = h('dialog', { class: wide ? 'wide' : '', 'aria-label': title });
    const close = (v) => { val = v; d.close(); };
    const attempt = (fn) => async (e) => {
      e?.preventDefault?.();
      err.textContent = '';
      const btns = [...d.querySelectorAll('footer button')];
      btns.forEach((b) => (b.disabled = true));
      try { const v = await fn(); if (v !== undefined) close(v); } catch (x) { if (x) err.textContent = x.message; } finally { btns.forEach((b) => (b.disabled = false)); }
    };
    const { body, actions = [] } = build(close, d);
    const form = h('form', { method: 'dialog', style: { display: 'contents' } },
      h('header', {}, h('div', {}, h('h2', {}, title), sub && h('p', {}, sub)), iconBtn('x', 'Close', () => close(), { type: 'button' })),
      h('div', { class: 'in' }, body),
      h('footer', {}, err, actions.map((a) => h('button', { class: 'btn ' + (a.kind || ''), type: a.kind ? 'submit' : 'button', onclick: attempt(a.run || (() => { close(); })) }, a.icon && icon(a.icon), a.label))));
    d.append(form);
    d.addEventListener('close', () => { d.remove(); done(val); });
    document.body.append(d);
    d.showModal();
    const first = (d.querySelector('[autofocus]') || d.querySelector('.in input:not([type=radio]):not([type=checkbox]),.in textarea') || d.querySelector('footer .btn:last-child'));
    first?.focus();
    if (first?.value && first.select) first.select();
  });
}
export const confirmBox = (title, text, label, risk) =>
  dialog(title, text, () => ({ body: '', actions: [{ label: 'Cancel' }, { label, kind: risk ? 'risk' : 'pri', run: () => true }] }));
export const field = (label, input, hint) => h('div', { class: 'f' }, h('label', {}, label), input, hint && h('small', {}, hint));
export const check = (label, on, hint, onchange) => {
  const i = h('input', { type: 'checkbox', checked: !!on, onchange });
  const e = h('label', { class: 'ck' }, i, h('span', {}, label, hint && h('small', {}, hint)));
  e.input = i;
  return e;
};
export function options(name, list, val, onpick) {
  const e = h('div', { class: 'opts' }, list.map(([v, l, d]) => h('label', { class: 'opt' },
    h('input', { type: 'radio', name, value: v, checked: v === val, onchange: () => { e.value = v; onpick?.(v); } }), h('span', {}, h('b', {}, l), d && h('small', {}, d)))));
  e.value = val;
  return e;
}
export function select(list, val, onchange) {
  return h('select', { onchange: (e) => onchange?.(e.target.value) }, list.map(([v, l]) => h('option', { value: String(v), selected: String(v) === String(val) }, l)));
}

// Replacing a button between press and release swallows the click, so redraws
// wait until the pointer is up.
let pressed = false;
const waiting = new Set();
const release = () => setTimeout(() => { pressed = false; const l = [...waiting]; waiting.clear(); l.forEach((f) => f()); });
addEventListener('pointerdown', () => { pressed = true; }, true);
addEventListener('pointerup', release, true);
addEventListener('pointercancel', release, true);
addEventListener('pointermove', (e) => { if (pressed && !e.buttons) release(); }, true);
export const settled = (fn) => () => { if (pressed) waiting.add(fn); else fn(); };
