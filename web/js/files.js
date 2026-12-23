// Opening, saving and choosing files.
import { h, icon, iconBtn, api, dialog, field, fail, toast, busy, confirmBox, stem, dirOf, upload, blobFromPath, ago } from './util.js';
import { app, addTab, closeTab, adopt, finishEdit, savePrefs } from './app.js';

// Paths use forward slashes everywhere; only what people read is turned.
export const nice = (p) => (/^([A-Za-z]:|\/\/)/.test(p || '') ? p.replace(/\//g, '\\') : p);
let lastDir = '';
const startDir = () => lastDir || dirOf(app.tab?.v.path) || app.prefs.dir || app.start.home;
const keepDir = (p) => { lastDir = dirOf(p); if (app.prefs.dir !== lastDir) savePrefs({ dir: lastDir }); };

// -> list of paths, or null
export async function pickOpen({ title = 'Open a PDF', images = false, multiple = false } = {}) {
  const r = await api('dialog', { Kind: 'open', Title: title, Images: images, Multiple: multiple });
  const l = r.unsupported ? await browse({ title, images, multiple }) : r.paths;
  if (l?.length) keepDir(l[0]);
  return l?.length ? l : null;
}
export async function pickSave(title, name) {
  if (!/^(\/|[A-Za-z]:\/)/.test(name)) name = startDir().replace(/\/?$/, '/') + name;
  const r = await api('dialog', { Kind: 'save', Title: title, Name: name });
  const ext = name.match(/\.\w+$/)?.[0] || '';
  let p = r.unsupported ? await browse({ title, save: name.split('/').pop(), dir: dirOf(name) }) : r.path;
  if (!p) return null;
  if (ext && !p.toLowerCase().endsWith(ext)) p += ext;
  keepDir(p);
  return p;
}
function browse({ title, images, multiple, save, dir }) {
  let here = dir || startDir(), rows = [], picked = new Set();
  const list = h('div', { class: 'fl', role: 'listbox' }), where = h('input', { type: 'text', 'aria-label': 'Folder' });
  const name = h('input', { type: 'text', 'aria-label': 'File name', autofocus: '' });
  name.value = save || '';
  return dialog(title, null, (close) => {
    const go = async (d) => {
      try {
        const r = await api('files?' + new URLSearchParams({ dir: d, images: images ? '1' : '' }));
        here = r.dir; where.value = here; picked.clear();
        rows = r.entries.filter((e) => e.dir || /digital ID/.test(title) === /\.(p12|pfx)$/i.test(e.name)).filter((e) => e.dir || !/a picture/.test(title) || !/\.pdf$/i.test(e.name));
        list.replaceChildren(...rows.map((e) => h('button', { type: 'button', class: 'row', role: 'option', onclick: (x) => {
          if (e.dir) return go(e.path);
          if (save !== undefined) { name.value = e.name; return; }
          if (!(multiple && (x.ctrlKey || x.shiftKey || multiple === true))) picked.clear();
          picked.has(e.path) ? picked.delete(e.path) : picked.add(e.path);
          [...list.children].forEach((b, i) => b.classList.toggle('on', picked.has(rows[i].path)));
        }, ondblclick: () => !e.dir && save === undefined && close([e.path]) }, icon(e.dir ? 'folder' : /\.pdf$/i.test(e.name) ? 'file-text' : 'file-image'), h('p', {}, e.name), !e.dir && h('small', {}, ago(e.time)))));
        if (!rows.length) list.append(h('div', { class: 'empty' }, 'Nothing to show in this folder'));
        list.scrollTop = 0;
      } catch (e) { fail(e); }
    };
    where.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); go(where.value); } });
    go(here);
    return {
      body: h('div', { class: 'fbrowse' }, h('div', { class: 'crumbs' }, iconBtn('chevron-up', 'Up one folder', () => go(here + '/..'), { type: 'button', style: 'width:36px;height:36px' }), iconBtn('home', 'Home folder', () => go(app.start.home), { type: 'button', style: 'width:36px;height:36px' }), where), list, save !== undefined && h('div', { style: 'margin-top:12px' }, name)),
      actions: [{ label: 'Cancel' }, { label: save !== undefined ? 'Save' : 'Open', kind: 'pri', run: async () => {
        if (save === undefined) { if (!picked.size) throw new Error('Choose a file'); return [...picked]; }
        const n = name.value.trim();
        if (!n || n.includes('/')) throw new Error('Enter a file name');
        if (rows.some((e) => !e.dir && e.name === n) && !(await confirmBox('Replace this file?', `“${n}” already exists in this folder.`, 'Replace', true))) return undefined;
        return here.replace(/\/?$/, '/') + n;
      } }],
    };
  }, true);
}

async function withPassword(name, call) {
  let v;
  try { v = await call(''); } catch (e) {
    if (e.code !== 'password') throw e;
    const pw = h('input', { type: 'password', 'aria-label': 'Password' });
    v = await dialog('This document is locked', `Enter the password to open “${name}”.`, () => ({ body: field('Password', pw), actions: [{ label: 'Cancel' }, { label: 'Unlock', kind: 'pri', icon: 'lock-open', run: async () => { try { return await call(pw.value); } catch (x) { pw.select(); throw x.code === 'password' ? new Error('That password is not right') : x; } } }] }));
  }
  return v;
}
export async function openPath(p) {
  try {
    const name = p.split('/').pop();
    const v = await withPassword(name, (pw) => busy('Opening ' + name, () => api('open', { Path: p, Password: pw })));
    return v && addTab(v);
  } catch (e) { fail(e); }
}
export async function openFile(f) { // dropped or pasted files have no path
  try {
    if (/^image\/(png|jpeg)$/.test(f.type)) return addTab(await busy('Opening', async () => api('create', { Name: f.name.replace(/\.\w+$/, '') + '.pdf', Blobs: [await upload(f)] })));
    const blob = await upload(f), v = await withPassword(f.name, (pw) => busy('Opening ' + f.name, () => api('open', { Blob: blob, Name: f.name, Password: pw })));
    return v && addTab(v);
  } catch (e) { fail(e); }
}
export async function openDialog(multiple = true) {
  try { let t; for (const p of (await pickOpen({ multiple })) || []) t = await openPath(p); return t; } catch (e) { fail(e); }
}
export async function pickPicture() {
  const l = await pickOpen({ title: 'Choose a picture', images: true });
  if (!l) return null;
  const id = await blobFromPath(l[0]);
  const r = await fetch(`/api/doc/-/asset/${id}`);
  if (!r.ok) throw new Error('That is not a PNG or JPEG picture');
  return describe(await r.blob());
}
export async function describe(blob) { const b = await createImageBitmap(blob); return { blob, w: b.width, h: b.height }; }

export async function save(as, t = app.tab) {
  if (!t) return false;
  await finishEdit();
  if (document.activeElement?.closest?.('.fld')) document.activeElement.blur();
  await t.chain;
  if (t.v.sigsStale && !as && !t.warned) {
    const ok = await dialog('This document is signed', 'Your changes will invalidate its digital signature. Save a copy to keep the signed original intact.', () => ({ body: '', actions: [{ label: 'Save anyway', run: () => 'save' }, { label: 'Save a copy', kind: 'pri', run: () => 'copy' }] }));
    if (!ok) return false;
    if (ok === 'copy') as = true; else t.warned = true;
  }
  let Path = t.v.path;
  try {
    if (as || !Path) {
      Path = await pickSave('Save as', `${dirOf(Path)}${stem(t.v.name)}${as && t.v.path ? ' copy' : ''}.pdf`);
      if (!Path) return false;
    }
    adopt(t, await busy('Saving', () => api(`doc/${t.id}/save`, { Path })));
    toast(`Saved ${t.v.name}`);
    return true;
  } catch (e) { fail(e); return false; }
}
export async function tryClose(t) {
  if (t === app.tab) await finishEdit();
  await t.chain;
  if (t.v.dirty) {
    const r = await dialog(`Save changes to “${t.v.name}”?`, 'If you close without saving, your changes are lost.', () => ({ body: '', actions: [{ label: "Don't save", run: () => 'no' }, { label: 'Cancel' }, { label: 'Save', kind: 'pri', run: () => 'yes' }] }));
    if (!r) return false;
    if (r === 'yes' && !(await save(false, t))) return false;
  }
  await closeTab(t);
  return true;
}
