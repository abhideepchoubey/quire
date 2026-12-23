// The start screen.
import { $, h, icon, api, ago, fail, plural, toast } from './util.js';
import { app, on, addTab, setToolbar } from './app.js';
import { openDialog, openPath, nice } from './files.js';
import * as D from './dialogs.js';
import { art } from './art.js';

const home = $('#home');
const covers = new Map();
const then = (fn) => async () => { const t = await openDialog(false); if (t) fn(); };

function render() {
  document.body.classList.toggle('athome', !app.tab);
  if (app.tab) return home.replaceChildren();
  const tasks = [
    ['combine', 'Combine files', 'Join PDFs and pictures into one', D.combine],
    ['signature', 'Sign a document', 'Draw, type or use a digital ID', then(() => setToolbar('sign', 'signature'))],
    ['lock', 'Lock or unlock', 'Add or remove a password', then(() => { setToolbar('protect', 'select'); app.tab.v.security.locked ? D.unlock() : D.protect(); })],
    ['files', 'Delete or arrange pages', 'Remove, turn, copy and reorder', then(() => setToolbar('pages', 'select'))],
    ['droplets', 'Add a watermark', 'On every page or just some', then(() => { setToolbar('edit', 'select'); D.watermark(); })],
    ['scan-text', 'Recognise text', 'Make scans searchable', then(D.ocr)],
    ['file-output', 'Export', 'To Word, pictures or plain text', then(() => D.exportAs())],
    ['minimize-2', 'Make it smaller', 'Shrink pictures for email', then(D.compress)],
  ];
  const rec = app.prefs.recent || [];
  home.replaceChildren(h('div', { class: 'hw' },
    (app.start.recovery || []).map((r) => h('div', { class: 'rescue' }, icon('info'), h('span', { class: 'grow' }, h('b', {}, r.name || 'Untitled'), ` has unsaved work from ${ago(r.time).toLowerCase()}.`), h('button', { class: 'btn', onclick: () => rescue(r, true) }, 'Discard'), h('button', { class: 'btn pri', onclick: () => rescue(r) }, 'Restore'))),
    h('div', { class: 'desk' },
      h('div', { class: 'open' }, h('h1', {}, 'Put your mark on ', h('em', {}, 'any PDF')), h('p', {}, 'Open a file, or drop one anywhere here. Everything stays on this computer.'),
        h('div', { class: 'cta' }, h('button', { class: 'btn pri', onclick: () => openDialog() }, icon('folder-open'), 'Open PDF'), h('button', { class: 'btn', onclick: D.blank }, icon('file-plus'), 'Blank page')),
        ['highlight', 'pen', 'pencil', 'marker'].map((t, n) => art(t, ['#ffd84d', '#1b3f8b', '#14231e', '#1f7a4d'][n]))),
      h('div', { class: 'tasks' }, tasks.map(([ic, l, d, run]) => h('button', { onclick: run }, icon(ic), h('span', {}, h('b', {}, l), h('small', {}, d)))))),
    h('h2', {}, 'Recent'),
    rec.length ? h('div', { class: 'recent' }, rec.slice(0, 12).map((r) => {
      const cov = h('div', { class: 'cov' }, icon(r.locked ? 'lock' : 'file-text'));
      if (!r.locked) cover(r).then((u) => u && cov.replaceChildren(h('img', { src: u, alt: '' })));
      return h('button', { title: nice(r.path), onclick: () => openPath(r.path) }, cov, h('b', {}, r.name), h('small', {}, `${ago(r.time)}, ${plural(r.pages || 1, 'page')}`));
    })) : h('div', { class: 'empty', style: 'text-align:left;padding:4px 0' }, 'Documents you open will be listed here.')));
}
function cover(r) {
  const k = r.path + r.time;
  if (!covers.has(k)) covers.set(k, api('thumb?path=' + encodeURIComponent(r.path)).then((x) => 'data:image/png;base64,' + x.png, () => null));
  return covers.get(k);
}
async function rescue(r, Discard) {
  try {
    const v = await api('recovery', { ID: r.id, Discard: !!Discard }).catch((e) => { if (e.code !== 'password') throw e; return D.askPassword(r.name, (Password) => api('recovery', { ID: r.id, Password })); });
    if (!v) return;
    app.start.recovery = app.start.recovery.filter((x) => x !== r);
    if (Discard) render(); else { addTab(v); toast('Restored. Save it to keep it'); }
  } catch (e) { fail(e); }
}
on('home', async (at) => {
  render();
  if (!at) return;
  const st = await api('start').catch(() => null);
  if (st) { app.prefs.recent = st.prefs.recent; if (!app.tab) render(); }
});
