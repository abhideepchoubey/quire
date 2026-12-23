// Entry point: window chrome, toolbars, keyboard, start-up.
import { $, h, icon, iconBtn, api, fail, toast, popup, settled } from './util.js';
import { app, on, emit, loadPrefs, savePrefs, addTab, show, send, setToolbar, pickTool, finishEdit, select, pageText } from './app.js';
import * as V from './view.js';
import * as T from './tools.js';
import './props.js';
import { openPanel, toggle, addBookmark, sigWord } from './panels.js';
import * as O from './organize.js';
import * as F from './files.js';
import * as D from './dialogs.js';
import * as S from './sigs.js';
import { present, presenting } from './present.js';
import * as K from './keys.js';
import { ask } from './ask.js';
import './home.js';

// ---- What each mode offers. Items: [icon, label, tool or function, flags]
const tool = (ic, l, t, c) => ({ ic, l, tool: t, c });
const act = (ic, l, run, f = {}) => ({ ic, l, run, ...f });
const turn = (deg) => () => send({ op: 'rotate', pages: [app.tab.page], deg, label: 'Rotate page' });
const addImage = async () => { const p = await F.pickPicture().catch(fail); if (p) T.placeImage(p); };
const SEL = tool('mouse-pointer-2', 'Select', 'select');
const MODES = {
  view: ['book-open', 'View', () => [SEL, tool('hand', 'Move', 'hand'), 0, act('presentation', 'Present', () => command('present')), 0, act('search', 'Find', () => openPanel('search')), act('bookmark', 'Bookmark', addBookmark), 0, act('rotate-ccw', 'Turn left', turn(270)), act('rotate-cw', 'Turn right', turn(90)), 0, act('printer', 'Print', D.print), act('info', 'Properties', D.properties)]],
  comment: ['message-square', 'Comment', () => [SEL, 0, tool('highlighter', 'Highlight', 'highlight', 1), tool('underline', 'Underline', 'underline', 1), tool('strikethrough', 'Strike', 'strike', 1), tool('waves', 'Squiggle', 'squiggly', 1), 0, tool('pen', 'Pen', 'pen', 1), tool('pencil', 'Pencil', 'pencil', 1), tool('paintbrush', 'Marker', 'marker', 1), tool('eraser', 'Eraser', 'eraser'), 0, tool('type', 'Text', 'text', 1), tool('sticky-note', 'Note', 'note', 1), tool('stamp', 'Stamp', 'stamp', 1), 0, tool('square', 'Rectangle', 'rect', 1), tool('circle', 'Ellipse', 'ellipse', 1), tool('minus', 'Line', 'line', 1), tool('move-up-right', 'Arrow', 'arrow', 1)]],
  edit: ['file-pen', 'Edit', () => [tool('pencil-line', 'Edit page', 'content'), SEL, 0, tool('type', 'Add text', 'text'), act('image', 'Add picture', addImage), tool('link', 'Add link', 'link'), 0, tool('crop', 'Crop', 'crop'), act('droplets', 'Watermark', D.watermark), act('hash', 'Numbering', () => D.numbering())]],
  pages: ['files', 'Pages', () => { const n = O.chosen.size; return [act('file-plus', 'Add blank', D.insertBlank), act('files', 'Insert file', D.insertFile), 0, act('rotate-ccw', 'Turn left', () => O.pageOp('rotateLeft'), { off: !n }), act('rotate-cw', 'Turn right', () => O.pageOp('rotate'), { off: !n }), act('copy', 'Duplicate', () => O.pageOp('duplicate'), { off: !n }), act('trash-2', 'Delete', () => O.pageOp('delete'), { off: !n }), 0, act('file-output', 'Extract', D.extract), act('scissors', 'Split', D.split), act('combine', 'Combine', D.combine), 0, act('square-check', n === app.tab.v.pages.length ? 'Select none' : 'Select all', () => O.choose(n === app.tab.v.pages.length ? [] : app.tab.v.pages.map((_, i) => i)))]; }],
  forms: ['text-cursor-input', 'Forms', () => [tool('mouse-pointer-2', 'Fill in', 'select'), 0, tool('type', 'Add text', 'text'), tool('check', 'Check', 'markCheck'), tool('x', 'Cross', 'markCross'), tool('dot', 'Dot', 'markDot'), tool('calendar', 'Date', 'date'), 0, tool('text-cursor-input', 'Text field', 'fieldText'), tool('square-check', 'Checkbox', 'fieldCheck'), tool('list', 'Dropdown', 'fieldCombo'), 0, act('layers', 'Flatten', D.flatten)]],
  sign: ['signature', 'Sign', () => [SEL, 0, tool('signature', 'Signature', 'signature'), act('user-round', 'Initials', initials), tool('calendar', 'Date', 'date'), tool('type', 'Add text', 'text'), 0, { ...tool('badge-check', 'Sign with digital ID', 'cert'), big: 1 }, act('key-round', 'Digital IDs', () => S.manageIDs().catch(fail)), act('shield-check', 'Check', () => openPanel('signatures'))]],
  protect: ['shield', 'Protect', () => { const k = app.tab.v.security.locked, r = app.tab.annots.some((a) => a.type === 'redact'); return [act('lock', k ? 'Change password' : 'Lock', D.protect, { big: !k }), act('lock-open', 'Unlock', D.unlock, { off: !k, big: k }), 0, tool('eye-off', 'Mark to redact', 'redact'), act('search', 'Find to redact', () => openPanel('search')), act('check', 'Apply redactions', D.applyRedactions, { off: !r, big: r, risk: r }), 0, act('info', 'Remove hidden info', D.sanitize)]; }],
  convert: ['file-output', 'Convert', () => [act('file-text', 'To Word', () => D.exportAs('docx')), act('file-image', 'To pictures', () => D.exportAs('png')), act('align-left', 'To text', () => D.exportAs('txt')), 0, act('scan-text', 'Recognise text', D.ocr), act('minimize-2', 'Reduce size', D.compress), act('layers', 'Flatten', D.flatten), 0, act('combine', 'Combine', D.combine), act('split', 'Split', D.split)]],
};
const FIRST = { view: 'select', comment: 'highlight', edit: 'content', pages: 'select', forms: 'select', sign: 'select', protect: 'select', convert: 'select' };

async function initials() {
  const x = S.sigList().find((y) => y.kind === 'initials') || (await S.signaturePad('initials'));
  if (x) T.placeImage(await S.sigBlob(x));
}
async function mode(m) {
  if (m === app.mode) return;
  await setToolbar(m, FIRST[m]);
  if (m === 'sign' && S.sigList().length) pickTool('signature');
}

// ---- Drawing the chrome
const rail = $('#rail'), bar = $('#toolbar');
const chrome = settled(() => {
  const t = app.tab;
  document.title = t ? `${t.v.name}${t.v.dirty ? ' (edited)' : ''} - Quire` : 'Quire';
  $('#tabs').replaceChildren(...app.tabs.map((x) => h('div', { class: 'tab' + (x === t ? ' on' : ''), role: 'tab', tabindex: '0', 'aria-selected': String(x === t), title: F.nice(x.v.path) || x.v.name, onclick: () => show(x), onauxclick: (e) => e.button === 1 && F.tryClose(x), onkeydown: (e) => e.key === 'Enter' && e.target === e.currentTarget && show(x) },
    x.v.dirty && h('i', { title: 'Unsaved changes' }), x.v.security.locked && icon('lock'), h('span', {}, x.v.name), h('button', { title: 'Close', 'aria-label': `Close ${x.v.name}`, onclick: (e) => { e.stopPropagation(); F.tryClose(x); } }, icon('x')))),
    app.tabs.length ? h('button', { class: 'tabAdd', title: 'Open another PDF', 'aria-label': 'Open another PDF', onclick: () => F.openDialog() }, icon('plus')) : '');
  const v = t?.v;
  const b = (ic, title, run, off, c = 'doc') => h('button', { class: c, title, 'aria-label': title, disabled: !!off, onclick: run }, icon(ic));
  $('#topActions').replaceChildren(
    h('button', { class: 'askBtn', title: K.tip('Find any tool in your own words', 'ask'), 'aria-label': 'What do you want to do?', onclick: whatNow }, icon('search'), h('span', {}, 'What do you want to do?'), h('kbd', {}, K.label('ask'))),
    b('undo-2', v?.undo ? K.tip(`Undo ${v.undo.toLowerCase()}`, 'undo') : 'Undo', undo, !v?.undo), b('redo-2', v?.redo ? K.tip(`Redo ${v.redo.toLowerCase()}`, 'redo') : 'Redo', redo, !v?.redo), h('hr', { class: 'doc' }),
    b('printer', K.tip('Print', 'print'), D.print),
    b(dark() ? 'sun' : 'moon', dark() ? 'Light appearance' : 'Dark appearance', () => { savePrefs({ theme: dark() ? 'light' : 'dark' }); emit('theme'); }, false, ''),
    b('ellipsis', 'More', more, false, ''),
    h('button', { class: 'save doc', disabled: !v?.dirty, title: K.tip('Save', 'save'), onclick: () => F.save() }, icon(v?.dirty ? 'save' : 'check'), v?.dirty ? 'Save' : 'Saved'));
  rail.replaceChildren(...Object.entries(MODES).map(([k, [ic, l]]) => h('button', { class: k === app.mode ? 'on' : '', 'aria-pressed': String(k === app.mode), title: K.tip(l, 'm:' + k), onclick: () => mode(k) }, h('b', {}, icon(ic)), l)));
  drawBar(); banner(); pager();
});
const toolbar = settled(() => drawBar());
function drawBar() {
  const keep = bar.scrollLeft;
  bar.replaceChildren();
  if (!app.tab) return;
  if (app.mode !== 'pages') bar.append(h('button', { class: 'sidebtn' + (app.sideOpen ? ' on' : ''), title: K.tip('Side panel', 'side'), 'aria-pressed': String(!!app.sideOpen), 'aria-label': 'Side panel', onclick: toggle }, icon('panel-left')));
  for (const x of MODES[app.mode][2]()) {
    if (!x) { bar.append(h('hr')); continue; }
    const on = x.tool && x.tool === app.tool;
    bar.append(h('button', { class: [on && 'on', x.big && 'big', x.risk && 'risk'].filter(Boolean).join(' '), disabled: !!x.off, title: x.tool ? K.tip(x.l, 't:' + x.tool) : null, 'aria-pressed': x.tool ? String(on) : null, onclick: () => { emit('pop'); if (!x.tool) return x.run(); pickTool(x.tool); if (x.tool === 'cert') { if (app.tab.v.security.restricted) return emit('restricted'); toast('Drag a box where the signature should appear'); } } }, icon(x.ic), x.l, x.c && h('span', { class: 'dot', style: `background:${app.tools[x.tool]?.color || 'transparent'}` })));
  }
  bar.append(h('button', { class: 'dock', title: low() ? 'Move the tools to the top' : 'Move the tools to the bottom', 'aria-label': low() ? 'Move the tools to the top' : 'Move the tools to the bottom', onclick: moveTray }, icon(low() ? 'chevron-up' : 'chevron-down')));
  bar.scrollLeft = keep;
}
// The tray sits above the page, or below it for those who like it there.
const low = () => app.prefs.tray === 'bottom';
const place = () => { document.body.classList.toggle('low', low()); drawBar(); };
const moveTray = () => { savePrefs({ tray: low() ? 'top' : 'bottom' }); place(); };
on('tray', place);
// A narrow window cannot show the whole tray: the wheel slides it.
bar.addEventListener('wheel', (e) => { if (!e.deltaX) bar.scrollLeft += e.deltaY; }, { passive: true });
let shutBanner = '';
function banner() {
  const e = $('#banner'), v = app.tab?.v;
  e.className = ''; e.replaceChildren();
  if (!v) return;
  if (v.security.restricted) return e.append(icon('lock'), h('span', { class: 'grow' }, 'The author protected this document against changes.'), h('button', { onclick: D.unlock }, 'Enter permissions password'));
  if (v.signatures?.length && shutBanner !== v.id + v.sigsStale) {
    const bad = v.signatures.find((x) => !x.valid), x = bad || v.signatures[v.signatures.length - 1], [ic, word, k] = sigWord(x, v.sigsStale);
    e.className = k === 'warn' ? '' : k;
    e.append(icon(ic), h('span', { class: 'grow' }, `Signed by ${x.name || 'unknown'}. ${word}.`), h('button', { onclick: () => openPanel('signatures') }, 'Details'), iconBtn('x', 'Hide', () => { shutBanner = v.id + v.sigsStale; banner(); }));
  } else if (v.fields.length && app.mode === 'view' && shutBanner !== v.id + 'f') {
    e.className = 'good';
    e.append(icon('text-cursor-input'), h('span', { class: 'grow' }, 'This is a form. Click a blue field to fill it in.'), iconBtn('x', 'Hide', () => { shutBanner = v.id + 'f'; banner(); }));
  }
}
function pager() {
  const e = $('#pager'), t = app.tab;
  if (!t) return e.replaceChildren();
  if (!e.firstChild) {
    const i = h('input', { type: 'text', inputmode: 'numeric', 'aria-label': 'Page number' });
    i.addEventListener('change', () => { const n = parseInt(i.value, 10); if (n) V.goTo(n - 1); i.blur(); pager(); });
    i.addEventListener('focus', () => i.select());
    e.append(iconBtn('chevron-left', 'Previous page', () => V.goTo(app.tab.page - 1)), i, h('span'), iconBtn('chevron-right', 'Next page', () => V.goTo(app.tab.page + 1)), h('hr'), iconBtn('zoom-out', 'Zoom out', () => zoom(-1)),
      h('button', { class: 'pct', title: 'Zoom', onclick: (x) => { const r = x.currentTarget.getBoundingClientRect(); popup(r.left - 60, r.top - 330, [{ icon: 'panels-top-left', label: 'Fit width', key: K.label('fit'), run: () => V.fitTo('width') }, { icon: 'maximize', label: 'Fit page', run: () => V.fitTo('page') }, null, ...[50, 75, 100, 150, 200, 400].map((p) => ({ icon: 'search', label: p + '%', run: () => V.setZoom((p / 100) * V.PT) }))]); } }), iconBtn('zoom-in', 'Zoom in', () => zoom(1)));
  }
  const i = e.querySelector('input');
  if (document.activeElement !== i) i.value = t.page + 1;
  e.querySelector('span').textContent = `of ${t.v.pages.length}`;
  e.querySelector('.pct').textContent = Math.round((t.zoom / V.PT) * 100) + '%';
}
const STEPS = [25, 33, 50, 67, 80, 90, 100, 110, 125, 150, 175, 200, 250, 300, 400, 600, 800];
function zoom(d) {
  const z = (app.tab.zoom / V.PT) * 100, n = d > 0 ? STEPS.find((x) => x > z + 1) : STEPS.findLast((x) => x < z - 1);
  if (n) V.setZoom((n / 100) * V.PT);
}
const undo = async () => { await finishEdit(); if (app.tab) send({ op: 'undo' }); }, redo = async () => { await finishEdit(); if (app.tab) send({ op: 'redo' }); };
function more(e) {
  const r = e.currentTarget.getBoundingClientRect(), d = !!app.tab;
  popup(r.right - 230, r.bottom + 6, [
    { icon: 'folder-open', label: 'Open', key: K.label('open'), run: () => F.openDialog() }, { icon: 'file-plus', label: 'New blank document', run: D.blank }, { icon: 'combine', label: 'Combine files', run: D.combine }, null,
    ...(d ? [{ icon: 'presentation', label: 'Present', key: K.label('present'), run: () => command('present') }, { icon: 'save', label: 'Save as', key: K.label('saveAs'), run: () => F.save(true) }, { icon: 'file-output', label: 'Export', run: () => D.exportAs() }, { icon: 'info', label: 'Document properties', run: D.properties }, null] : []),
    { icon: 'user-round', label: 'Preferences', run: D.preferences }, { icon: 'keyboard', label: 'Keyboard shortcuts', key: K.label('keys'), run: K.editor }, { icon: 'info', label: 'About Quire', run: D.about }]);
}

// ---- Popover for selected text
let pop;
on('pop', (e) => {
  pop?.remove(); pop = null;
  if (!e) return;
  const ro = app.tab.v.security.restricted, b = (ic, l, run) => h('button', { title: l, 'aria-label': l, onclick: async () => { pop?.remove(); pop = null; await run(); } }, icon(ic));
  pop = h('div', { id: 'pop' }, (!ro || app.tab.v.security.copy) && b('copy', 'Copy', () => T.copyText()), !ro && [b('highlighter', 'Highlight', () => T.markSelection('highlight')), b('underline', 'Underline', () => T.markSelection('underline')), b('strikethrough', 'Strike through', () => T.markSelection('strike')), b('waves', 'Squiggly line', () => T.markSelection('squiggly')),
    b('sticky-note', 'Highlight and comment', async () => { const l = await T.markSelection('highlight'); if (l?.length) { select([l[0].id]); emit('focusnote'); } }), b('eye-off', 'Mark for redaction', () => T.markSelection('redact'))]);
  document.body.append(pop);
  const r = pop.getBoundingClientRect();
  pop.style.left = Math.max(8, Math.min(innerWidth - r.width - 8, e.clientX - r.width / 2)) + 'px';
  pop.style.top = (e.clientY > 130 ? e.clientY - r.height - 16 : e.clientY + 18) + 'px';
});
$('#canvas').addEventListener('scroll', () => pop && emit('pop'), { passive: true });

// ---- Reactions
const dark = () => document.documentElement.dataset.theme === 'dark';
const mq = matchMedia('(prefers-color-scheme:dark)');
const theme = () => { const t = app.prefs.theme || 'auto'; document.documentElement.dataset.theme = t === 'auto' ? (mq.matches ? 'dark' : 'light') : t; chrome(); };
mq.addEventListener('change', theme);
on('theme', theme);
for (const ev of ['chrome', 'tab', 'view', 'tool', 'home']) on(ev, chrome);
on('annots', () => { if (app.mode === 'protect' || app.mode === 'comment') toolbar(); });
on('ink', toolbar);
on('page', pager); on('zoom', pager);
on('extract', D.extract);
on('restricted', () => D.unlock());
on('editlink', (a) => D.link(null, a));
on('signhere', (a) => { app.mode = 'sign'; setToolbar('sign', 'select').then(() => S.certSign(a)).catch(fail); });
on('area', async (a) => {
  try {
    if (a.tool === 'crop') { await D.crop(a); pickTool('select'); }
    else if (a.tool === 'link') { await D.link(a); pickTool('select'); }
    else if (a.tool === 'cert') { await S.certSign(a); pickTool('select'); }
    else if (a.tool.startsWith('field')) { await D.addField(a); pickTool('select'); }
    else if (a.tool === 'redact') pickTool('select');
  } catch (e) { fail(e); }
});
$('#homeBtn').onclick = () => (app.tab ? show(null) : app.tabs.length && show(app.tabs[app.tabs.length - 1]));

// ---- Commands, reached by key, by the Mac menu bar or by a tooltip
const near = (d) => { const n = app.tabs.length, i = app.tabs.indexOf(app.tab); if (n) show(app.tabs[(i + d + n) % n]); };
const onPages = (k) => () => { if (app.mode !== 'pages' || !O.chosen.size) O.choose([app.tab.page]); return O.pageOp(k); };
const RUN = {
  ask: () => whatNow(),
  open: () => F.openDialog(), blank: D.blank, combine: D.combine, keys: K.editor, prefs: D.preferences, about: D.about, next: () => near(1), prev: () => near(-1),
  save: () => F.save(), saveAs: () => F.save(true), print: D.print, close: () => F.tryClose(app.tab), export: () => D.exportAs(), info: D.properties,
  undo, redo, duplicate: () => T.copySel() && T.pasteSel(), find: async () => { if (app.mode === 'pages') await mode('view'); openPanel('search'); },
  watermark: D.watermark, numbering: () => D.numbering(), picture: addImage,
  pageDelete: onPages('delete'), pageRight: onPages('rotate'), pageLeft: onPages('rotateLeft'), pageCopy: onPages('duplicate'), pageBlank: D.insertBlank, extract: D.extract,
  zoomIn: () => zoom(1), zoomOut: () => zoom(-1), fit: () => V.fitTo('width'), side: toggle,
  present: async () => { await finishEdit(); emit('pop'); present(); },
};
const ANY = new Set(['ask', 'open', 'blank', 'combine', 'keys', 'prefs', 'about', 'next', 'prev']); // work without a document
const TYPING = new Set([...ANY, 'save', 'saveAs', 'print', 'close', 'find', 'zoomIn', 'zoomOut', 'fit', 'present']); // work while typing
const HOME = { select: 'view', hand: 'view', content: 'edit', signature: 'sign', redact: 'protect' };
function command(id) {
  if (!app.tab && !ANY.has(id)) return;
  const [k, v] = id.split(':');
  if (k === 'm') return mode(v);
  if (k !== 't') return Promise.resolve(RUN[id]()).catch(fail);
  const here = MODES[app.mode][2]().some((x) => x && x.tool === v);
  return setToolbar(here ? null : HOME[v] || 'comment', v);
}

// ---- Every job in everyday words: [icon, name, other words for it, command or function, 1 = suggested first]
const inMode = (m, f) => async () => { await mode(m); return f(); };
const JOBS = [
  ['highlighter', 'Highlight text', 'mark colour color yellow', 't:highlight', 1],
  ['signature', 'Sign with my signature', 'autograph name handwritten initials signed', 't:signature', 1],
  ['pencil-line', 'Change text on the page', 'edit correct fix typo rewrite modify words content', 't:content', 1],
  ['lock', 'Lock with a password', 'protect encrypt secure private add permission', inMode('protect', D.protect), 1],
  ['trash-2', 'Delete this page', 'remove erase cut pages', 'pageDelete', 1],
  ['combine', 'Combine files', 'merge join together several pdfs pictures', 'combine', 1],
  ['file-text', 'Turn into a Word document', 'convert export docx doc office', () => D.exportAs('docx'), 1],
  ['minimize-2', 'Make the file smaller', 'compress reduce shrink size email big large', D.compress, 1],
  ['lock-open', 'Remove the password', 'unlock decrypt open delete protection', () => (app.tab.v.security.locked ? D.unlock() : toast('This document has no password'))],
  ['files', 'Arrange pages', 'reorder move sort organise organize order drag delete several', 'm:pages'],
  ['rotate-cw', 'Turn the page right', 'rotate sideways clockwise pages', 'pageRight'], ['rotate-ccw', 'Turn the page left', 'rotate sideways anticlockwise pages', 'pageLeft'],
  ['file-plus', 'Add a blank page', 'insert new empty pages', 'pageBlank'], ['files', 'Add pages from another file', 'insert append import pdf', inMode('pages', D.insertFile)],
  ['copy', 'Duplicate this page', 'copy repeat pages', 'pageCopy'], ['file-output', 'Save some pages as a new file', 'extract take out pages', 'extract'], ['scissors', 'Split into several files', 'divide separate cut pages', D.split],
  ['pen', 'Draw with a pen', 'write ink freehand handwriting blue', 't:pen'], ['pencil', 'Draw with a pencil', 'sketch write freehand', 't:pencil'], ['paintbrush', 'Draw with a marker', 'thick felt brush freehand', 't:marker'], ['eraser', 'Erase drawings', 'rubber remove delete ink clean', 't:eraser'],
  ['underline', 'Underline text', 'line under', 't:underline'], ['strikethrough', 'Cross out text', 'strike through delete', 't:strike'], ['waves', 'Squiggly line under text', 'wavy spelling underline', 't:squiggly'],
  ['type', 'Write on the page', 'add type text box fill words letters', 't:text'], ['sticky-note', 'Add a note', 'comment sticky remark annotation', 't:note'], ['stamp', 'Stamp it', 'approved draft paid confidential rubber add', 't:stamp'],
  ['square', 'Draw a rectangle', 'box square shape frame', 't:rect'], ['circle', 'Draw a circle', 'ellipse oval round shape', 't:ellipse'], ['minus', 'Draw a line', 'straight shape', 't:line'], ['move-up-right', 'Draw an arrow', 'point shape', 't:arrow'],
  ['image', 'Add a picture', 'image photo logo insert jpg png', 'picture'], ['link', 'Add a link', 'url website web address hyperlink', inMode('edit', () => pickTool('link'))], ['crop', 'Crop the page', 'trim margins cut edges', inMode('edit', () => pickTool('crop'))],
  ['droplets', 'Add a watermark', 'draft confidential background', 'watermark'], ['hash', 'Number the pages', 'add page numbers header footer numbering', 'numbering'],
  ['text-cursor-input', 'Fill in a form', 'complete fields boxes', 'm:forms'], ['square-check', 'Make a form field', 'create checkbox dropdown add text fields', inMode('forms', () => toast('Choose Text field, Checkbox or Dropdown, then drag a box on the page'))],
  ['calendar', 'Add the date', 'today day', inMode('sign', () => pickTool('date'))], ['check', 'Add a tick', 'check mark cross box', inMode('forms', () => pickTool('markCheck'))],
  ['badge-check', 'Sign with a digital ID', 'certificate digital signature verified pfx', inMode('sign', () => { if (app.tab.v.security.restricted) return emit('restricted'); pickTool('cert'); toast('Drag a box where the signature should appear'); })],
  ['shield-check', 'Check the signatures', 'verify valid validate digital trust', () => openPanel('signatures')],
  ['eye-off', 'Black out private text', 'redact hide censor cover remove sensitive', 't:redact'], ['info', 'Remove hidden information', 'metadata author clean sanitize private', D.sanitize],
  ['file-image', 'Turn pages into pictures', 'convert export images png jpg photo', () => D.exportAs('png')], ['align-left', 'Save as plain text', 'convert export txt', () => D.exportAs('txt')],
  ['scan-text', 'Make a scan searchable', 'ocr recognise recognize text scanned read copy', D.ocr], ['layers', 'Make marks permanent', 'flatten lock annotations forms', D.flatten],
  ['folder-open', 'Open a PDF', 'load another', 'open'], ['file-plus', 'Start a blank document', 'new create empty', 'blank'], ['save', 'Save', 'keep store', 'save'], ['save', 'Save as a new file', 'copy rename another name', 'saveAs'], ['printer', 'Print', 'paper printer', 'print'], ['presentation', 'Present full screen', 'presentation slideshow slides show fullscreen projector f11', 'present'],
  ['undo-2', 'Undo', 'back mistake reverse', 'undo'], ['redo-2', 'Redo', 'again forward', 'redo'], ['bookmark', 'Bookmark this page', 'remember mark place', addBookmark], ['info', 'Document properties', 'title author details information size', 'info'],
  ['moon', 'Change between light and dark', 'theme night mode appearance black white', () => { savePrefs({ theme: dark() ? 'light' : 'dark' }); emit('theme'); }], ['panels-top-left', 'Move the tools to the top or bottom', 'toolbar tray position place layout adjust', () => moveTray()], ['keyboard', 'Change keyboard shortcuts', 'keys keymap hotkeys', 'keys'], ['user-round', 'Preferences', 'settings options name', 'prefs'],
];
const NO_DOC = new Set(['Change between light and dark', 'Move the tools to the top or bottom']);
function whatNow() {
  const jobs = JOBS.map(([ic, name, also, run, top]) => ({ icon: ic, name, also, top, key: typeof run === 'string' ? run : null, run: async () => {
    try {
      if (!app.tab && !ANY.has(run) && !NO_DOC.has(name) && !(await F.openDialog(false))) return;
      await (typeof run === 'string' ? command(run) : run());
    } catch (e) { fail(e); }
  } }));
  ask(jobs, app.tab && ((t) => { RUN.find().then(() => { const i = $('#side input'); i.value = t; i.dispatchEvent(new Event('input', { bubbles: true })); }); }));
}
// The Mac menu bar. Text fields keep their own undo.
window.quireMenu = (id) => {
  if (document.querySelector('dialog[open]') || (presenting() && id !== 'present')) return;
  if ((id === 'undo' || id === 'redo') && T.typing(document.activeElement)) return document.execCommand(id);
  command(id);
};
// Documents handed over while running.
window.quireOpen = async () => { for (const p of (await api('start')).open || []) await F.openPath(p); };

// ---- Keyboard
const copy = () => (app.tab.tsel ? (app.tab.v.security.restricted && !app.tab.v.security.copy ? toast('The author does not allow copying', true) : T.copyText()) : T.copySel());
addEventListener('keydown', (e) => {
  if (document.querySelector('dialog[open]')) return;
  const t = app.tab, ty = T.typing(e.target), go = (f) => { e.preventDefault(); f(); };
  const id = K.match(e);
  if (id && (t || ANY.has(id)) && (!ty || (TYPING.has(id) && (e.ctrlKey || e.metaKey || /^F\d/.test(e.key)))) && !(e.repeat && !id.startsWith('zoom'))) return go(() => command(id));
  if (!t) return;
  if (e.ctrlKey || e.metaKey) {
    if (ty) return;
    const k = e.key.toLowerCase();
    if (k === 'a') { if (app.mode === 'pages') return go(() => O.choose(t.v.pages.map((_, i) => i))); return go(async () => { const n = t.v.pages.length - 1; const x = await pageText(n); if (app.tool === 'select') { t.tsel = { a: [0, 0], b: [n, Math.max(0, x.chars.length - 1)] }; V.reoverlay(); } }); }
    if (k === 'c' && (t.tsel || app.sel.length)) return go(copy);
    if (k === 'x' && app.sel.length) return go(() => { T.copySel(); T.deleteSel(); });
    return;
  }
  if (ty || e.altKey) return;
  if (e.key === 'Escape') {
    if (T.cancelGesture()) return;
    if (app.sel.length || t.tsel || app.obj) return T.clearSel();
    if (app.tool !== 'select' && app.tool !== 'content') pickTool('select');
    return;
  }
  if (e.key === 'Delete' || e.key === 'Backspace') return go(() => (app.mode === 'pages' ? O.pageOp('delete') : T.deleteSel()));
  const d = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key];
  if (d && app.sel.length) { const n = e.shiftKey ? 10 : 1; if (T.nudge(d[0] * n, d[1] * n)) e.preventDefault(); return; }
  if (app.mode === 'pages') return;
  const cv = $('#canvas');
  if (d) return go(() => (d[0] ? (cv.scrollWidth > cv.clientWidth + 2 ? (cv.scrollLeft += d[0] * 60) : V.goTo(t.page + d[0])) : (cv.scrollTop += d[1] * 60)));
  if (e.key === 'PageDown' || e.key === 'PageUp') return go(() => (cv.scrollTop += (e.key === 'PageDown' ? 0.9 : -0.9) * cv.clientHeight));
  if (e.key === 'Home') return go(() => V.goTo(0));
  if (e.key === 'End') return go(() => V.goTo(t.v.pages.length - 1));
});
document.addEventListener('copy', (e) => { if (app.tab && !T.typing(e.target) && (app.tab.tsel || app.sel.length)) { e.preventDefault(); copy(); } });
addEventListener('paste', async (e) => {
  if (T.typing(e.target) || !app.tab) return;
  const f = [...(e.clipboardData?.files || [])].find((x) => /^image\/(png|jpeg)$/.test(x.type));
  if (f) T.placeImage(await F.describe(f)); else T.pasteSel();
});

// ---- Drag files in
let over = 0;
const hasFiles = (e) => [...(e.dataTransfer?.types || [])].includes('Files');
addEventListener('dragenter', (e) => { if (hasFiles(e)) { over++; document.body.classList.add('drop'); } });
addEventListener('dragleave', (e) => { if (hasFiles(e) && --over <= 0) { over = 0; document.body.classList.remove('drop'); } });
addEventListener('dragover', (e) => e.preventDefault());
addEventListener('drop', async (e) => {
  e.preventDefault(); over = 0; document.body.classList.remove('drop');
  const uris = (e.dataTransfer.getData('text/uri-list') || '').split(/\r?\n/).filter((u) => /^file:\/\/.*\.pdf$/i.test(u));
  if (uris.length) { for (const u of uris) await F.openPath(decodeURIComponent(new URL(u).pathname).replace(/^\/([A-Za-z]:)/, '$1')); return; }
  for (const f of [...e.dataTransfer.files]) await F.openFile(f);
});

// ---- Leaving
let leaving = false;
window.quireClose = async () => {
  if (leaving) return;
  leaving = true;
  try {
    for (const t of [...app.tabs]) if (t.v.dirty || t.pending) { await show(t); if (!(await F.tryClose(t))) return; } else await F.tryClose(t);
    await api('quit', {});
  } finally { leaving = false; }
};
addEventListener('beforeunload', (e) => { if (app.tabs.some((t) => t.v.dirty)) e.preventDefault(); });

// ---- Start
const live = new EventSource('/api/events');
let lost = null;
live.onerror = () => { lost ||= setTimeout(() => toast('Quire stopped running. Start it again to continue', true), 4000); };
live.onopen = () => { clearTimeout(lost); lost = null; };
(async () => {
  app.start = await api('start');
  loadPrefs(app.start.prefs);
  theme(); place();
  emit('home', true);
  for (const f of ['12px QSans', '700 12px QSans', 'italic 12px QSans', 'italic 700 12px QSans', '12px QSerif', '700 12px QSerif', '12px QMono']) document.fonts.load(f);
  for (const id of app.start.docs) addTab(await api('doc/' + id));
  for (const p of app.start.open || []) await F.openPath(p);
})().catch(fail);
