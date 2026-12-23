// Dialogs for whole-document actions.
import { h, icon, iconBtn, api, dialog, field, check, options, select, toast, fail, busy, plural, parsePages, stem, dirOf, blobFromPath, confirmBox, uid } from './util.js';
import { app, send, put, savePrefs, adopt, addTab, emit, finishEdit } from './app.js';
import { pickOpen, pickSave } from './files.js';
import { picked, active } from './organize.js';
import { rectDisp } from './geom.js';

const text = (v = '', a = {}) => { const i = h('input', { type: 'text', ...a }); i.value = v; return i; };
const num = (v, a = {}) => { const i = h('input', { type: 'number', ...a }); i.value = v; return i; };
const secret = (a = {}) => h('input', { type: 'password', autocomplete: 'new-password', ...a });
const need = () => { if (app.tab) return true; toast('Open a document first'); return false; };
const count = () => app.tab.v.pages.length;
const listText = (l) => { const o = []; for (let i = 0; i < l.length; i++) { let j = i; while (l[j + 1] === l[j] + 1) j++; o.push(j > i ? `${l[i] + 1}-${l[j] + 1}` : l[i] + 1); i = j; } return o.join(', '); };
const pagesField = (label = 'Pages') => { const i = text(active() ? listText(picked()) : '', { placeholder: `All ${count()} pages` }); const e = field(label, i, 'For example 1-3, 7. Leave empty for all.'); e.get = () => parsePages(i.value, count()); return e; };
const cancel = { label: 'Cancel' };
// Runs a document operation, keeping the dialog open with the message if it fails.
const op = async (o, label) => { await send(o, { throw: true, busy: label }); return true; };

export function askPassword(name, call) {
  const pw = secret();
  return dialog('This document is locked', `Enter the password to open “${name}”.`, () => ({ body: field('Password', pw), actions: [cancel, { label: 'Unlock', kind: 'pri', run: () => call(pw.value) }] }));
}

// ---- Create
const SIZES = [['595.28,841.89', 'A4'], ['612,792', 'Letter'], ['419.53,595.28', 'A5'], ['841.89,1190.55', 'A3'], ['612,1008', 'Legal']];
const sizePick = () => {
  const sz = select(SIZES, app.prefs.paper || SIZES[0][0]), or = select([['p', 'Portrait'], ['l', 'Landscape']], 'p');
  return { el: h('div', { class: 'two' }, field('Paper', sz), field('Direction', or)), get: () => { const [w, hh] = sz.value.split(',').map(Number); if (sz.value !== app.prefs.paper) savePrefs({ paper: sz.value }); return or.value === 'l' ? [hh, w] : [w, hh]; } };
};
export async function blank() {
  const s = sizePick(), v = await dialog('New blank document', null, () => ({ body: s.el, actions: [cancel, { label: 'Create', kind: 'pri', run: () => { const [W, H] = s.get(); return api('create', { Name: 'Untitled.pdf', W, H }); } }] }));
  if (v) addTab(v);
}
export async function combine() {
  let items = [];
  const box = h('div', { class: 'order' }), name = text('Combined');
  const move = (i, d) => { items.splice(i + d, 0, items.splice(i, 1)[0]); draw(); };
  const draw = () => box.replaceChildren(...(items.length ? items.map((p, i) => h('div', { class: 'row' }, icon(/\.pdf$/i.test(p) ? 'file-text' : 'file-image'), h('p', { class: 'grow' }, p.split('/').pop()), iconBtn('chevron-up', 'Move up', () => move(i, -1), { type: 'button', disabled: !i }), iconBtn('chevron-down', 'Move down', () => move(i, 1), { type: 'button', disabled: i === items.length - 1 }), iconBtn('x', 'Remove', () => { items.splice(i, 1); draw(); }, { type: 'button' }))) : [h('div', { class: 'empty' }, icon('combine'), 'Add PDFs and pictures, then put them in order.')]));
  const add = async () => { const l = await pickOpen({ title: 'Add PDFs or pictures', images: true, multiple: true }); if (l) { items.push(...l); draw(); } };
  if (app.tab?.v.path && !app.tab.v.dirty) items.push(app.tab.v.path);
  draw();
  const v = await dialog('Combine files', 'The originals are not changed.', () => ({ body: [box, h('button', { type: 'button', class: 'btn', style: 'margin:6px 0 16px', onclick: () => add().catch(fail) }, icon('plus'), 'Add files'), field('Name', name)],
    actions: [cancel, { label: 'Combine', kind: 'pri', run: async () => {
      if (!items.length) throw new Error('Add at least one file');
      return busy('Combining', async () => { const Blobs = []; for (const p of items) Blobs.push(await blobFromPath(p)); return api('create', { Name: (name.value.trim() || 'Combined') + '.pdf', Blobs }); });
    } }] }));
  if (v) { addTab(v); toast(`Combined into ${plural(v.pages.length, 'page')}. Save it to keep it`); }
}

// ---- Pages
const after = () => { const p = picked(); return active() && p.length ? p[p.length - 1] + 1 : app.tab.page + 1; };
export async function insertBlank() {
  const p = app.tab.v.pages[Math.max(0, after() - 1)];
  await send({ op: 'blank', at: after(), w: p.w, h: p.h, label: 'Insert blank page' });
}
export async function insertFile() {
  const at = after();
  try {
    const l = await pickOpen({ title: 'Insert pages from a PDF or picture', images: true });
    if (!l) return;
    const once = async (pw) => send({ op: 'insert', at, blob: await blobFromPath(l[0]), text: pw, label: 'Insert pages' }, { throw: true, busy: 'Inserting' });
    await once('').catch((e) => { if (e.code !== 'password') throw e; return askPassword(l[0].split('/').pop(), once); });
  } catch (e) { fail(e); }
}
export async function extract() {
  if (!need()) return;
  const ps = pagesField('Pages to extract'), del = check('Remove them from this document afterwards');
  await dialog('Extract pages', 'Copies pages into a new file.', () => ({ body: [ps, del], actions: [cancel, { label: 'Extract', kind: 'pri', run: async () => {
    const Pages = ps.get(), t = app.tab;
    if (del.input.checked && Pages.length >= count()) throw new Error('At least one page has to stay behind');
    const Path = await pickSave('Save extracted pages', `${dirOf(t.v.path)}${stem(t.v.name)} pages ${listText(Pages).replace(/, /g, '_')}.pdf`);
    if (!Path) return;
    await t.chain;
    await busy('Extracting', () => api(`doc/${t.id}/export`, { Kind: 'pdf', Path, Pages }));
    if (del.input.checked) await send({ op: 'deletePages', pages: Pages, label: 'Extract pages' });
    toast(`Extracted ${plural(Pages.length, 'page')} to ${Path.split('/').pop()}`);
    return true;
  } }] }));
}
export async function split() {
  if (!need()) return;
  const n = num(1, { min: '1', max: String(count()) });
  await dialog('Split document', `Cuts all ${count()} pages into separate files.`, () => ({ body: field('Pages in each file', n), actions: [cancel, { label: 'Split', kind: 'pri', run: async () => {
    const t = app.tab, Each = Math.floor(+n.value);
    if (!(Each >= 1)) throw new Error('Enter how many pages each file gets');
    const Path = await pickSave('Choose a name for the parts', `${dirOf(t.v.path)}${stem(t.v.name)}.pdf`);
    if (!Path) return;
    await t.chain;
    const r = await busy('Splitting', () => api(`doc/${t.id}/export`, { Kind: 'split', Path, Each }));
    toast(`Saved ${plural(r.files, 'file')} as ${Path.split('/').pop().replace(/\.pdf$/i, '')}-1.pdf and so on`);
    return true;
  } }] }));
}
export async function crop(area) {
  const all = check(`All ${count()} pages`, false);
  const res = await dialog('Crop to this area?', 'The part outside is hidden, not deleted. Use redaction to remove content for good.', () => ({ body: count() > 1 ? all : '', actions: [cancel, { label: 'Crop', kind: 'pri', run: () => op({ op: 'crop', pages: all.input.checked ? [] : [area.page], box: area.rect, label: 'Crop' }) }] }));
  if (!res) emit('annots', new Set([area.page]));
}

// ---- Stamping every page
const POS = [['tl', 'Top left'], ['tc', 'Top centre'], ['tr', 'Top right'], ['bl', 'Bottom left'], ['bc', 'Bottom centre'], ['br', 'Bottom right']];
export function watermark() {
  const t = text('CONFIDENTIAL'), c = h('input', { type: 'color', style: 'width:100%;height:36px;padding:3px' }), sz = select([['0', 'Fit the page'], ['24', 'Small'], ['48', 'Medium'], ['80', 'Large']], '0'), an = select([['45', 'Diagonal'], ['0', 'Level']], '45');
  const o = select([['0.12', 'Faint'], ['0.22', 'Light'], ['0.45', 'Strong'], ['1', 'Solid']], '0.22'), be = check('Behind the text', false, 'Hidden where the page has a solid background.'), ps = pagesField();
  c.value = '#b3261e';
  return dialog('Add a watermark', 'It becomes part of the page.', () => ({ body: [field('Text', t), h('div', { class: 'two' }, field('Size', sz), field('Direction', an), field('Strength', o), field('Colour', c)), ps, be], actions: [cancel, { label: 'Add watermark', kind: 'pri', run: () => {
    if (!t.value.trim()) throw new Error('Enter the text');
    return op({ op: 'stamp', label: 'Watermark', pages: ps.get(), stamp: { text: t.value.trim(), family: 'sans', bold: true, size: +sz.value, color: c.value, opacity: +o.value, angle: +an.value, pos: 'mc', margin: 0, behind: be.input.checked, start: 1, digits: 0 } }, 'Adding watermark');
  } }] }));
}
export function numbering(kind = 'page') {
  let k = kind;
  const own = text('Page {page} of {pages}'), pre = text('ABC-'), start = num(1, { min: '0' }), dig = num(6, { min: '1', max: '12' }), pos = select(POS, 'bc'), sz = num(10, { min: '5', max: '40' }), ps = pagesField();
  const extra = h('div');
  const draw = () => extra.replaceChildren(...(k === 'text' ? [field('Text', own, '{page} is the page number and {pages} the total.')] : k === 'bates' ? [h('div', { class: 'two' }, field('Prefix', pre), field('Digits', dig))] : []));
  draw();
  return dialog('Header, footer and numbers', null, () => ({
    body: [options('nk', [['page', 'Page numbers', '1, 2, 3'], ['text', 'Your own text', 'A header or footer, with or without numbers'], ['bates', 'Bates numbers', 'ABC-000001, for legal bundles']], k, (v) => { k = v; draw(); }), extra, h('div', { class: 'two' }, field('Position', pos), field('Size', sz), field('Start at', start)), ps],
    actions: [cancel, { label: 'Add', kind: 'pri', run: () => {
      const tx = k === 'page' ? '{page}' : k === 'bates' ? pre.value + '{bates}' : own.value;
      if (!tx.trim()) throw new Error('Enter the text');
      return op({ op: 'stamp', label: k === 'text' ? 'Header or footer' : 'Numbering', pages: ps.get(), stamp: { text: tx, family: 'sans', bold: false, size: +sz.value || 10, color: '#14231e', opacity: 1, angle: 0, pos: pos.value, margin: 28, behind: false, start: +start.value || 0, digits: +dig.value || 6 } }, 'Adding');
    } }],
  }));
}

// ---- Links and form fields
export async function link(area, old) {
  let k = old?.target != null ? 'page' : 'web';
  const u = text(old?.uri || '', { placeholder: 'example.com' }), p = num((old?.target ?? app.tab.page) + 1, { min: '1', max: String(count()) }), ex = h('div');
  const draw = () => ex.replaceChildren(k === 'web' ? field('Address', u) : field('Page', p));
  draw();
  const ok = await dialog(old ? 'Change link' : 'Add a link', null, () => ({ body: [options('lk', [['web', 'Web or mail address'], ['page', 'A page in this document']], k, (v) => { k = v; draw(); }), ex], actions: [cancel, { label: old ? 'Change' : 'Add link', kind: 'pri', run: () => {
    const a = { ...(old || { id: uid(), type: 'link', page: area.page, rect: area.rect }), uri: undefined, target: undefined };
    if (k === 'web') {
      let v = u.value.trim();
      if (!v) throw new Error('Enter an address');
      if (!/^(https?:|mailto:)/i.test(v)) v = (/^[^\s/@]+@[^\s/@]+$/.test(v) ? 'mailto:' : 'https://') + v;
      try { a.uri = new URL(v).href; } catch { throw new Error('That address does not look right'); }
    } else { const n = Math.floor(+p.value); if (!(n >= 1 && n <= count())) throw new Error(`Enter a page from 1 to ${count()}`); a.target = n - 1; }
    put(a, old ? 'Change link' : 'Link');
    return true;
  } }] }));
  if (!ok && area) emit('annots', new Set([area.page]));
}
export async function addField(area) {
  const type = { fieldText: 'text', fieldCheck: 'check', fieldCombo: 'combo' }[area.tool], names = new Set(app.tab.v.fields.map((f) => f.name));
  let n = 1; const stemName = { text: 'Text', check: 'Checkbox', combo: 'Choice' }[type];
  while (names.has(`${stemName} ${n}`)) n++;
  const name = text(`${stemName} ${n}`), opts = h('textarea', { placeholder: 'One choice per line' }), r = rectDisp(app.tab.v.pages[area.page], area.rect), multi = check('Several lines of text', r[3] - r[1] > 36);
  const ok = await dialog({ text: 'New text field', check: 'New checkbox', combo: 'New dropdown' }[type], null, () => ({ body: [field('Name', name), type === 'combo' && field('Choices', opts), type === 'text' && multi], actions: [cancel, { label: 'Add field', kind: 'pri', run: () => {
    const nm = name.value.trim(), list = opts.value.split('\n').map((x) => x.trim()).filter(Boolean);
    if (!nm) throw new Error('Enter a name');
    if (names.has(nm)) throw new Error('Another field already has that name');
    if (type === 'combo' && !list.length) throw new Error('Enter at least one choice');
    return op({ op: 'addField', label: 'Add field', field: { page: area.page, type, name: nm, rect: area.rect, options: list, multiline: type === 'text' && multi.input.checked } });
  } }] }));
  if (!ok) emit('annots', new Set([area.page]));
}

// ---- Protection
export function protect() {
  if (!need()) return;
  if (app.tab.v.security.restricted) return unlock();
  const open = check('Ask for a password to open', true), lim = check('Limit what others can do', false), u1 = secret(), u2 = secret(), o1 = secret();
  const pr = check('Print', true), cp = check('Copy text and pictures', false), an = check('Comment and fill in forms', true), ed = check('Change the document', false);
  const a = h('div', { class: 'two' }, field('Password', u1), field('Repeat password', u2)), b = h('div', {}, field('Permissions password', o1, 'Whoever knows this one can lift the limits. It must differ from the opening password.'), h('div', { class: 'f' }, h('label', {}, 'Others may'), pr, cp, an, ed));
  const sync = () => { a.classList.toggle('hide', !open.input.checked); b.classList.toggle('hide', !lim.input.checked); };
  open.input.onchange = lim.input.onchange = sync; sync();
  return dialog('Lock with a password', 'Uses 256-bit AES encryption. There is no way to recover a forgotten password.', () => ({ body: [open, a, lim, b], actions: [cancel, { label: 'Lock', kind: 'pri', icon: 'lock', run: () => {
    const user = open.input.checked ? u1.value : '', L = lim.input.checked;
    if (!open.input.checked && !L) throw new Error('Choose at least one kind of protection');
    if (open.input.checked && !user) throw new Error('Enter a password');
    if (user !== (open.input.checked ? u2.value : '')) throw new Error('The passwords do not match');
    if (L && !o1.value) throw new Error('Enter a permissions password');
    if (L && o1.value === user) throw new Error('Use two different passwords');
    return op({ op: 'protect', label: 'Lock', security: { user, owner: L ? o1.value : user, print: !L || pr.input.checked, copy: !L || cp.input.checked, edit: !L || ed.input.checked, annot: !L || an.input.checked } });
  } }] }), true);
}
export async function unlock() {
  if (!need()) return;
  const t = app.tab;
  if (!t.v.security.locked) return toast('This document is not locked');
  if (t.v.security.restricted) {
    const pw = secret();
    const v = await dialog('Permissions password needed', 'The author limited what can be done with this document. Enter the permissions password to edit it.', () => ({ body: field('Permissions password', pw), actions: [cancel, { label: 'Unlock', kind: 'pri', icon: 'lock-open', run: () => api(`doc/${t.id}/unlock`, { Password: pw.value }) }] }));
    if (v) { adopt(t, v); toast('Editing unlocked'); }
    return;
  }
  if (await confirmBox('Remove the password?', 'Anyone will be able to open and change the document once you save it.', 'Remove password')) send({ op: 'unprotect', label: 'Remove password' });
}
export async function applyRedactions() {
  const n = app.tab.annots.filter((a) => a.type === 'redact').length;
  if (!n) return toast('Mark something for redaction first');
  if (await confirmBox(`Remove ${plural(n, 'marked area')} for good?`, 'The text and pictures underneath are deleted from the document. After saving, nobody can bring them back.', 'Apply redactions', true)) send({ op: 'redact', label: 'Redact' }, { busy: 'Removing content' });
}
export async function sanitize() {
  if (await confirmBox('Remove hidden information?', 'Deletes the title, author, comments’ author names, scripts, attached files and other data that does not show on the page.', 'Remove')) send({ op: 'sanitize', label: 'Remove hidden information' }, { busy: 'Cleaning up' });
}

// ---- Convert
export async function exportAs(kind = 'docx') {
  if (!need()) return;
  let k = kind;
  const dpi = select([['96', 'Screen (96 dpi)'], ['150', 'Good (150 dpi)'], ['300', 'Print (300 dpi)']], '150'), q = field('Quality', dpi), ps = pagesField();
  const sync = () => q.classList.toggle('hide', k !== 'png' && k !== 'jpg');
  sync();
  await dialog('Export', null, () => ({ body: [options('ex', [['docx', 'Word document', 'Editable text with basic styling. Pictures and exact layout are left out.'], ['png', 'PNG pictures', 'One per page, best for text and drawings'], ['jpg', 'JPEG pictures', 'One per page, best for photos'], ['txt', 'Plain text']], k, (v) => { k = v; sync(); }), q, ps], actions: [cancel, { label: 'Export', kind: 'pri', run: async () => {
    const Pages = ps.get(), t = app.tab;
    await finishEdit();
    const Path = await pickSave('Export as', `${dirOf(t.v.path)}${stem(t.v.name)}.${k}`);
    if (!Path) return;
    await t.chain;
    const r = await busy('Exporting', () => api(`doc/${t.id}/export`, { Kind: k, Path, Pages, DPI: +dpi.value }));
    toast(r.files > 1 ? `Exported ${r.files} pictures to ${dirOf(Path)}` : `Exported ${Path.split('/').pop()}`);
    return true;
  } }] }));
}
export async function compress() {
  if (!need()) return;
  const o = options('cp', [['light', 'Light', 'Hardly visible, good for printing'], ['medium', 'Balanced', 'Good on screen and for everyday printing'], ['strong', 'Smallest', 'For email. Pictures lose some detail']], 'medium');
  await dialog('Reduce file size', `Shrinks the pictures inside. The file is ${mb(app.tab.v.size)} now.`, () => ({ body: o, actions: [cancel, { label: 'Reduce', kind: 'pri', run: () => op({ op: 'compress', level: o.value, label: 'Reduce size' }, 'Shrinking pictures') }] }));
}
const mb = (n) => (n < 1048576 ? Math.max(1, Math.round(n / 1024)) + ' KB' : (n / 1048576).toFixed(1) + ' MB');
const LANG = { eng: 'English', deu: 'German', fra: 'French', spa: 'Spanish', ita: 'Italian', por: 'Portuguese', nld: 'Dutch', hin: 'Hindi', rus: 'Russian', pol: 'Polish', ara: 'Arabic', chi_sim: 'Chinese (Simplified)', chi_tra: 'Chinese (Traditional)', jpn: 'Japanese', kor: 'Korean', tur: 'Turkish', ukr: 'Ukrainian', ben: 'Bengali', tam: 'Tamil', tel: 'Telugu', mar: 'Marathi', guj: 'Gujarati', pan: 'Punjabi', urd: 'Urdu' };
export async function ocr() {
  if (!need()) return;
  const r = await api('ocr').catch(() => ({}));
  if (!r.installed) return dialog('Text recognition needs Tesseract', 'It is a free program from your distribution. Install it with one of these commands, then try again. Extra languages come as separate packages.', () => ({ body: [['Debian, Ubuntu, Mint', 'sudo apt install tesseract-ocr'], ['Fedora', 'sudo dnf install tesseract'], ['Arch', 'sudo pacman -S tesseract tesseract-data-eng']].map(([l, c]) => { const i = text(c); i.readOnly = true; i.style.fontFamily = 'QMono'; return field(l, i); }), actions: [{ label: 'Close', kind: 'pri', run: () => true }] }));
  const langs = (r.languages || []).filter((l) => l !== 'osd'), lg = select(langs.map((l) => [l, LANG[l] || l]), app.prefs.ocrLang && langs.includes(app.prefs.ocrLang) ? app.prefs.ocrLang : langs.includes('eng') ? 'eng' : langs[0]), ps = pagesField();
  await dialog('Recognise text in scans', 'Adds an invisible text layer, so you can search, select and highlight. The look of the page does not change.', () => ({ body: [field('Language of the document', lg), ps], actions: [cancel, { label: 'Recognise', kind: 'pri', run: () => { savePrefs({ ocrLang: lg.value }); return op({ op: 'ocr', pages: ps.get(), lang: lg.value, label: 'Recognise text' }, 'Recognising text'); } }] }));
}
export async function flatten() {
  if (!need()) return;
  if (await confirmBox('Flatten the document?', 'Comments, drawings and form fields become part of the page and can no longer be changed separately.', 'Flatten')) send({ op: 'flatten', label: 'Flatten' }, { busy: 'Flattening' });
}

// ---- Document
export async function properties() {
  if (!need()) return;
  const t = app.tab, i = await api(`doc/${t.id}/info`).catch(fail);
  if (!i) return;
  const f = { title: text(i.title), author: text(i.author), subject: text(i.subject), keywords: text(i.keywords) }, p = t.v.pages[t.page], mm = (v) => Math.round((v * 25.4) / 72);
  const ro = t.v.security.restricted;
  if (ro) Object.values(f).forEach((x) => (x.disabled = true));
  await dialog('Document properties', t.v.path || 'Not saved yet', () => ({ body: [field('Title', f.title), field('Author', f.author), field('Subject', f.subject), field('Keywords', f.keywords), h('p', { style: 'color:var(--dim);font-size:13px' }, [plural(count(), 'page'), `${mm(p.w)} × ${mm(p.h)} mm`, mb(t.v.size), i.version && `PDF ${i.version}`, i.producer && `made with ${i.producer}`].filter(Boolean).join(', '))],
    actions: ro ? [{ label: 'Close' }] : [cancel, { label: 'Save', kind: 'pri', run: () => op({ op: 'info', label: 'Properties', info: { title: f.title.value, author: f.author.value, subject: f.subject.value, keywords: f.keywords.value } }) }] }));
}
export async function print() {
  if (!need()) return;
  await finishEdit();
  if (app.tab.v.security.restricted && !app.tab.v.security.print) return toast('The author does not allow printing', true);
  const r = await api('printers').catch(() => ({ printers: [] }));
  if (!r.printers?.length) return dialog('No printer found', r.available ? 'Add a printer in your system settings, then try again.' : 'Quire prints through CUPS, which does not seem to be running on this computer.', () => ({ body: '', actions: [{ label: 'Close', kind: 'pri', run: () => true }] }));
  const pr = select(r.printers.map((p) => [p.name, p.name.replace(/_/g, ' ')]), (r.printers.find((p) => p.default) || r.printers[0]).name), n = num(1, { min: '1', max: '99' }), du = check('Print on both sides'), ps = pagesField();
  await dialog('Print', app.tab.v.name, () => ({ body: [h('div', { class: 'two', style: 'grid-template-columns:2fr 1fr' }, field('Printer', pr), field('Copies', n)), ps, du], actions: [cancel, { label: 'Print', kind: 'pri', icon: 'printer', run: async () => {
    const t = app.tab, Pages = ps.get();
    await t.chain;
    await busy('Sending to the printer', () => api(`doc/${t.id}/print`, { Printer: pr.value, Copies: +n.value || 1, Pages, Duplex: du.input.checked }));
    toast('Sent to the printer');
    return true;
  } }] }));
}
export async function preferences() {
  const a = text(app.prefs.author || ''), th = options('th', [['auto', 'Same as the system'], ['light', 'Light'], ['dark', 'Dark']], app.prefs.theme || 'auto', (v) => { savePrefs({ theme: v }); emit('theme'); });
  await dialog('Preferences', null, () => ({ body: [field('Your name', a, 'Shown on the comments you write.'), h('div', { class: 'f' }, h('label', {}, 'Appearance'), th)], actions: [{ label: 'Done', kind: 'pri', run: () => { savePrefs({ author: a.value.trim() }); return true; } }] }));
}
const KEYS = [['Open', 'Ctrl O'], ['Save', 'Ctrl S'], ['Save as', 'Ctrl Shift S'], ['Print', 'Ctrl P'], ['Find', 'Ctrl F'], ['Undo', 'Ctrl Z'], ['Redo', 'Ctrl Shift Z'], ['Close document', 'Ctrl W'], ['Next document', 'Ctrl Tab'], ['Zoom', 'Ctrl + and −'], ['Fit width', 'Ctrl 0'], ['Select', 'V'], ['Move the page', 'Space'], ['Highlight', 'H'], ['Underline', 'U'], ['Pen', 'P'], ['Pencil', 'B'], ['Eraser', 'E'], ['Text box', 'T'], ['Note', 'N'], ['Duplicate', 'Ctrl D'], ['Delete', 'Del'], ['Nudge', 'Arrow keys'], ['Back to Select', 'Esc']];
export const shortcuts = () => dialog('Keyboard shortcuts', null, () => ({ body: h('div', { class: 'keys' }, KEYS.map(([l, k]) => h('div', {}, l, h('kbd', {}, k)))), actions: [{ label: 'Close', kind: 'pri', run: () => true }] }), true);
export const about = () => dialog('Quire ' + app.start.version, 'A PDF editor for Linux. Your documents never leave this computer.', () => ({ body: h('p', { style: 'font-size:13.5px;color:var(--dim)' }, 'Built with PDFium, pdfcpu, pdfsign, wazero, the Liberation fonts, Hanken Grotesk and Lucide icons.'), actions: [{ label: 'Close', kind: 'pri', run: () => true }] }));
