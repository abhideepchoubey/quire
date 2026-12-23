// Keyboard shortcuts: the list, how keys are read and shown, and the screen
// where they are changed.
import { h, icon, iconBtn, dialog } from './util.js';
import { app, savePrefs } from './app.js';

export const MAC = /Mac/.test(navigator.platform);
export const WIN = /Win/.test(navigator.platform);

// [id, label, default]. "mod" is Command on a Mac and Ctrl elsewhere.
const GROUPS = [
  ['Document', [['open', 'Open', 'mod+o'], ['blank', 'New blank document', 'mod+n'], ['save', 'Save', 'mod+s'], ['saveAs', 'Save as', 'mod+shift+s'], ['print', 'Print', 'mod+p'], ['close', 'Close document', 'mod+w'], ['next', 'Next document', 'ctrl+tab'], ['prev', 'Previous document', 'ctrl+shift+tab'], ['combine', 'Combine files', 'mod+shift+m'], ['export', 'Export', 'mod+shift+e'], ['info', 'Document properties', '']]],
  ['Edit', [['undo', 'Undo', 'mod+z'], ['redo', 'Redo', 'mod+shift+z'], ['duplicate', 'Duplicate', 'mod+d'], ['ask', 'What do you want to do?', 'mod+k'], ['find', 'Find', 'mod+f'], ['watermark', 'Add a watermark', 'mod+shift+k'], ['numbering', 'Number the pages', ''], ['picture', 'Add a picture', 'mod+shift+i']]],
  ['Pages', [['pageDelete', 'Delete this page', 'mod+backspace'], ['pageRight', 'Turn right', ']'], ['pageLeft', 'Turn left', '['], ['pageBlank', 'Insert blank page', ''], ['pageCopy', 'Duplicate this page', ''], ['extract', 'Extract pages', '']]],
  ['Tools', [['t:select', 'Select', 'v'], ['t:hand', 'Move the page', 'd'], ['t:highlight', 'Highlight', 'h'], ['t:underline', 'Underline', 'u'], ['t:strike', 'Strike through', 'k'], ['t:squiggly', 'Squiggly line', ''], ['t:pen', 'Pen', 'p'], ['t:pencil', 'Pencil', 'b'], ['t:marker', 'Marker', 'm'], ['t:eraser', 'Eraser', 'e'], ['t:text', 'Text box', 't'], ['t:note', 'Note', 'n'], ['t:stamp', 'Stamp', 's'], ['t:rect', 'Rectangle', 'r'], ['t:ellipse', 'Ellipse', 'o'], ['t:line', 'Line', 'l'], ['t:arrow', 'Arrow', 'a'], ['t:content', 'Edit text on the page', 'i'], ['t:signature', 'Signature', 'g'], ['t:redact', 'Mark to redact', 'x']]],
  ['Go to', [['present', 'Present', MAC ? 'mod+shift+p' : 'f11'], ['m:view', 'View', '1'], ['m:comment', 'Comment', '2'], ['m:edit', 'Edit', '3'], ['m:pages', 'Pages', '4'], ['m:forms', 'Forms', '5'], ['m:sign', 'Sign', '6'], ['m:protect', 'Protect', '7'], ['m:convert', 'Convert', '8'], ['zoomIn', 'Zoom in', 'mod+='], ['zoomOut', 'Zoom out', 'mod+-'], ['fit', 'Fit width', 'mod+0'], ['side', 'Side panel', 'mod+b'], ['keys', 'Keyboard shortcuts', 'f1']]],
];
const ALL = new Map(GROUPS.flatMap(([, l]) => l.map((c) => [c[0], c])));
const tidy = (k) => (MAC ? k : k.replace(/^ctrl\+/, 'mod+'));
export const keyOf = (id) => app.prefs.keys?.[id] ?? tidy(ALL.get(id)?.[2] || '');

// Reads a key press as "mod+shift+s". Symbols already include Shift.
export function read(e) {
  let k = e.key.toLowerCase();
  if (['control', 'shift', 'alt', 'meta', 'dead', 'altgraph', 'process', 'unidentified', 'capslock'].includes(k)) return '';
  const phys = /^Key([A-Z])$/.exec(e.code)?.[1].toLowerCase() || /^Digit(\d)$/.exec(e.code)?.[1];
  if (phys && (e.altKey || !/^[\x20-\x7e]$/.test(k))) k = phys; // other alphabets, and Option on a Mac
  if (k === ' ') k = 'space';
  if (k === '+' && (e.ctrlKey || e.metaKey)) k = '=';
  const symbol = k.length === 1 && !/[a-z0-9]/.test(k), mod = MAC ? e.metaKey : e.ctrlKey;
  return [mod && 'mod', MAC && e.ctrlKey && 'ctrl', e.altKey && 'alt', e.shiftKey && !symbol && 'shift', k].filter(Boolean).join('+');
}
const NAMES = { space: 'Space', tab: 'Tab', backspace: 'Backspace', delete: 'Del', enter: 'Enter', escape: 'Esc', arrowup: '↑', arrowdown: '↓', arrowleft: '←', arrowright: '→', '-': '−', '=': '+' };
const SIGNS = { ctrl: '⌃', alt: '⌥', shift: '⇧', mod: '⌘', backspace: '⌫', delete: '⌦', enter: '↩', tab: '⇥', escape: 'esc' };
export function show(combo) {
  if (!combo) return '';
  const p = combo.split('+'), one = (x) => NAMES[x] || (x.length === 1 || /^f\d+$/.test(x) ? x.toUpperCase() : x);
  if (MAC) return ['ctrl', 'alt', 'shift', 'mod', ...p.slice(-1)].filter((x) => p.includes(x)).map((x) => SIGNS[x] || one(x)).join('');
  return p.map((x) => ({ mod: 'Ctrl', alt: 'Alt', shift: 'Shift' })[x] || one(x)).join('+');
}
export const label = (id) => show(keyOf(id));
export const tip = (text, id) => (label(id) ? `${text} (${label(id)})` : text);

export function match(e) {
  const c = read(e);
  if (!c) return null;
  for (const id of ALL.keys()) if (keyOf(id) === c) return id;
  return { 'mod+y': 'redo', f11: 'present' }[c] || null;
}

// Keys with a fixed meaning, so no command can take them.
const FIXED = [['mod+c', 'Copy'], ['mod+x', 'Cut'], ['mod+v', 'Paste'], ['mod+a', 'Select all'], ['delete', 'Delete the selection'], ['escape', 'Back to Select']];
const taken = new Set([...FIXED.map((x) => x[0]), 'backspace', 'enter', 'tab', 'shift+tab', 'space', 'arrowup', 'arrowdown', 'arrowleft', 'arrowright', 'home', 'end', 'pageup', 'pagedown', ...(MAC ? ['mod+q', 'mod+h', 'mod+m', 'mod+,'] : ['alt+f4'])]);

export function editor() {
  const rows = h('div', { class: 'keymap' });
  let wait = null; // the command waiting for a key
  const set = (id, v) => { savePrefs({ keys: { ...(app.prefs.keys || {}), [id]: v } }); };
  const draw = () => rows.replaceChildren(...GROUPS.map(([g, l]) => h('section', {}, h('h3', {}, g), l.map(([id, name, def]) => {
    const own = app.prefs.keys?.[id] !== undefined && app.prefs.keys[id] !== tidy(def);
    return h('div', {}, h('span', {}, name),
      own ? iconBtn('undo-2', `Back to ${show(tidy(def)) || 'no key'}`, () => { const o = [...ALL.keys()].find((x) => x !== id && def && keyOf(x) === tidy(def)); const k = { ...app.prefs.keys }; delete k[id]; if (o) k[o] = ''; savePrefs({ keys: k }); draw(); }, { type: 'button' }) : '',
      h('button', { type: 'button', class: 'key' + (wait === id ? ' wait' : '') + (keyOf(id) ? '' : ' none'), 'data-cmd': id, 'aria-label': `${name}: ${label(id) || 'no key'}. Change`, onclick: () => { wait = wait === id ? null : id; draw(); rows.querySelector(`[data-cmd="${id}"]`).focus(); } }, wait === id ? 'Press keys' : label(id) || 'Add'));
  }))), h('section', {}, h('h3', {}, 'Always the same'), FIXED.map(([k, n]) => h('div', {}, h('span', {}, n), h('kbd', {}, show(k)))), h('div', {}, h('span', {}, 'Move the page'), h('kbd', {}, 'Hold Space'))));
  draw();
  return dialog('Keyboard shortcuts', 'Choose a key to change it. Press Backspace to leave a command without one.', (close, d) => {
    const say = (m) => { d.querySelector('.err').textContent = m; };
    d.addEventListener('cancel', (e) => { if (wait) e.preventDefault(); });
    d.addEventListener('keydown', (e) => {
      if (!wait) return;
      const c = read(e), id = wait;
      e.preventDefault(); e.stopPropagation();
      if (!c) return;
      say('');
      const done = () => { wait = null; draw(); rows.querySelector(`[data-cmd="${id}"]`)?.focus(); };
      if (c === 'escape') return done();
      if (c === 'backspace') { set(id, ''); return done(); }
      if (taken.has(c)) return say(`${show(c)} always does the same thing. Choose another`);
      const other = [...ALL.keys()].find((x) => x !== id && keyOf(x) === c);
      const k = { ...(app.prefs.keys || {}), [id]: c };
      if (other) k[other] = '';
      savePrefs({ keys: k });
      done();
      if (other) say(`“${ALL.get(other)[1]}” had ${show(c)} and now has no key`);
    }, true);
    return { body: rows, actions: [{ label: 'Reset all', run: () => { savePrefs({ keys: {} }); wait = null; draw(); } }, { label: 'Done', kind: 'pri', run: () => true }] };
  }, true);
}
