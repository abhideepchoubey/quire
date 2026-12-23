// Handwritten signatures and digital IDs.
import { h, icon, iconBtn, api, dialog, field, check, select, upload, toast, fail, busy, uid, confirmBox, stem, dirOf, blobFromPath } from './util.js';
import { app, savePrefs, adopt, emit, finishEdit } from './app.js';
import { rectDisp } from './geom.js';
import { pickOpen, pickSave } from './files.js';

const FACES = ['Caveat', 'Great Vibes', 'Homemade Apple', 'Mrs Saint Delafield', 'Dancing Script'];
const INKS = ['#14231e', '#1b3f8b', '#1b5fa8'];
export const sigList = () => app.prefs.sigs || [];
const toBlob = (c) => new Promise((ok) => c.toBlob(ok, 'image/png'));
const dataBlob = (u) => new Blob([Uint8Array.from(atob(u.split(',')[1]), (c) => c.charCodeAt(0))], { type: 'image/png' });
export const sigBlob = async (x) => ({ blob: dataBlob(x.png), w: x.w, h: x.h, width: x.kind === 'initials' ? 60 : 160, label: x.kind === 'initials' ? 'Initials' : 'Signature' });

function trim(c, pad = 8) {
  const x = c.getContext('2d'), d = x.getImageData(0, 0, c.width, c.height).data;
  let a = c.width, b = c.height, r = -1, t = -1;
  for (let j = 0; j < c.height; j++) for (let i = 0; i < c.width; i++) if (d[(j * c.width + i) * 4 + 3] > 12) { a = Math.min(a, i); r = Math.max(r, i); b = Math.min(b, j); t = Math.max(t, j); }
  if (r < 0) return null;
  const w = r - a + 1 + pad * 2, hh = t - b + 1 + pad * 2, f = Math.min(1, 1100 / w), o = h('canvas', { width: Math.ceil(w * f), height: Math.ceil(hh * f) });
  o.getContext('2d').drawImage(c, a - pad, b - pad, w, hh, 0, 0, o.width, o.height);
  return o;
}
// Photos of signatures: keep the ink, drop the paper.
function lift(img) {
  const f = Math.min(1, 1600 / img.width), c = h('canvas', { width: Math.round(img.width * f), height: Math.round(img.height * f) }), x = c.getContext('2d');
  x.drawImage(img, 0, 0, c.width, c.height);
  const im = x.getImageData(0, 0, c.width, c.height), d = im.data, l = [];
  let clear = false;
  for (let i = 0; i < d.length; i += 4) { if (d[i + 3] < 250) clear = true; if (i % 64 === 0) l.push(d[i] * 0.3 + d[i + 1] * 0.59 + d[i + 2] * 0.11); }
  if (!clear) {
    const paper = l.sort((a, b) => a - b)[Math.floor(l.length * 0.6)];
    for (let i = 0; i < d.length; i += 4) { const v = d[i] * 0.3 + d[i + 1] * 0.59 + d[i + 2] * 0.11; d[i + 3] = Math.max(0, Math.min(255, ((paper * 0.88 - v) / (paper * 0.35)) * 255)); }
    x.putImageData(im, 0, 0);
  }
  return c;
}

export function signaturePad(kind = 'sig') {
  let how = 'draw', ink = INKS[0], face = FACES[0], pic = null, strokes = [];
  const what = kind === 'initials' ? 'initials' : 'signature';
  return dialog(`Add your ${what}`, 'Saved on this computer so you can reuse it.', () => {
    const pad = h('canvas', { class: 'pad', width: 1260, height: 380, 'aria-label': `Draw your ${what} here` });
    const redraw = () => {
      const x = pad.getContext('2d');
      x.clearRect(0, 0, pad.width, pad.height);
      x.strokeStyle = x.fillStyle = ink; x.lineCap = x.lineJoin = 'round';
      for (const p of strokes) {
        if (p.length === 1) { x.beginPath(); x.arc(p[0][0], p[0][1], 4, 0, 7); x.fill(); }
        for (let i = 1; i < p.length; i++) {
          const a = p[i - 1], b = p[i], z = p[i - 2] || a;
          x.lineWidth = b[2];
          x.beginPath(); x.moveTo((z[0] + a[0]) / 2, (z[1] + a[1]) / 2); x.quadraticCurveTo(a[0], a[1], (a[0] + b[0]) / 2, (a[1] + b[1]) / 2); x.stroke();
        }
      }
    };
    let cur = null;
    const at = (e) => { const r = pad.getBoundingClientRect(); return [((e.clientX - r.left) / r.width) * pad.width, ((e.clientY - r.top) / r.height) * pad.height]; };
    pad.onpointerdown = (e) => { pad.setPointerCapture(e.pointerId); cur = [[...at(e), 7]]; strokes.push(cur); redraw(); };
    pad.onpointermove = (e) => {
      if (!cur) return;
      for (const c of e.getCoalescedEvents?.().length ? e.getCoalescedEvents() : [e]) {
        const [x, y] = at(c), l = cur[cur.length - 1], d = Math.hypot(x - l[0], y - l[1]);
        if (d > 3) cur.push([x, y, l[2] + (Math.max(3.4, 9 - d * 0.09) - l[2]) * 0.35]);
      }
      redraw();
    };
    pad.onpointerup = pad.onpointercancel = () => { cur = null; };
    const name = h('input', { type: 'text', maxlength: '48', placeholder: kind === 'initials' ? 'Your initials' : 'Your name' });
    name.value = kind === 'initials' ? (app.prefs.author || '').split(/\s+/).map((w) => w[0] || '').join('') : app.prefs.author || '';
    const faces = h('div', { class: 'faces' });
    const drawFaces = () => faces.replaceChildren(...FACES.map((f) => h('button', { type: 'button', class: f === face ? 'on' : '', style: `font-family:"${f}";color:${ink}`, 'aria-label': f, onclick: () => { face = f; drawFaces(); } }, name.value || 'Your name')));
    name.addEventListener('input', drawFaces);
    const prev = h('div', { class: 'pad', style: 'display:grid;place-items:center;cursor:default' }, h('span', { style: 'color:#586a63' }, 'A photo on white paper works well'));
    const panes = {
      draw: h('div', {}, h('div', { class: 'padwrap' }, pad), h('button', { type: 'button', class: 'btn', style: 'margin-top:10px', onclick: () => { strokes = []; redraw(); } }, icon('eraser'), 'Clear')),
      type: h('div', {}, h('div', { class: 'f' }, name), faces),
      upload: h('div', {}, prev, h('button', { type: 'button', class: 'btn', style: 'margin-top:10px', onclick: async () => {
        const { pickPicture } = await import('./files.js');
        const p = await pickPicture().catch(fail);
        if (!p) return;
        pic = trim(lift(await createImageBitmap(p.blob)));
        if (pic) { pic.style.cssText = 'max-width:90%;max-height:160px'; prev.replaceChildren(pic); } else toast('No ink found in that picture', true);
      } }, icon('image'), 'Choose a picture')),
    };
    const hold = h('div', {}, panes.draw);
    const tab = (v, l, ic) => h('button', { type: 'button', class: v === how ? 'on' : '', onclick: (e) => { how = v; [...e.currentTarget.parentNode.children].forEach((b) => b.classList.toggle('on', b === e.currentTarget)); hold.replaceChildren(panes[v]); inks.classList.toggle('hide', v === 'upload'); if (v === 'type') { drawFaces(); name.focus(); } } }, icon(ic), l);
    const inks = h('div', { class: 'sw' }, INKS.map((c) => h('button', { type: 'button', style: `background:${c}`, class: c === ink ? 'on' : '', 'aria-label': 'Ink ' + c, onclick: (e) => { ink = c; [...inks.children].forEach((b) => b.classList.toggle('on', b === e.currentTarget)); redraw(); drawFaces(); } })));
    return {
      body: [h('div', { style: 'display:flex;align-items:center;gap:16px;margin-bottom:14px' }, h('div', { class: 'seg grow' }, tab('draw', 'Draw', 'pen'), tab('type', 'Type', 'type'), tab('upload', 'Upload', 'upload')), inks), hold],
      actions: [{ label: 'Cancel' }, { label: `Use this ${what}`, kind: 'pri', run: async () => {
        let c = null;
        if (how === 'draw') c = strokes.length && trim(pad);
        else if (how === 'upload') c = pic;
        else if (name.value.trim()) {
          const f = `160px "${face}"`;
          await document.fonts.load(f, name.value);
          const t = h('canvas', { width: 3000, height: 520 }), x = t.getContext('2d');
          x.font = f; x.fillStyle = ink; x.textBaseline = 'middle'; x.fillText(name.value.trim(), 160, 260);
          c = trim(t);
        }
        if (!c) throw new Error({ draw: `Draw your ${what} first`, type: 'Type your name first', upload: 'Choose a picture first' }[how]);
        const x = { id: uid(), kind, png: c.toDataURL('image/png'), w: c.width, h: c.height };
        await savePrefs({ sigs: [x, ...sigList()].slice(0, 6) });
        emit('sigs');
        return x;
      } }],
    };
  }, true);
}

// ---- Digital IDs -------------------------------------------------------
const idLine = (d) => `${d.selfSigned ? 'Made in Quire' : 'Issued by ' + d.issuer}, valid until ${new Date(d.expires).toLocaleDateString()}`;
export function newID() {
  const name = h('input', { type: 'text', autocomplete: 'off' }), mail = h('input', { type: 'email' }), org = h('input', { type: 'text' });
  const p1 = h('input', { type: 'password', autocomplete: 'new-password' }), p2 = h('input', { type: 'password', autocomplete: 'new-password' });
  name.value = app.prefs.author || '';
  return dialog('Create a digital ID', 'A digital ID proves a document has not changed since you signed it. Because you issue this one yourself, others will see it as unverified until they choose to trust it.', () => ({
    body: [field('Full name', name), h('div', { class: 'two' }, field('Email (optional)', mail), field('Organisation (optional)', org)), h('div', { class: 'two' }, field('Password', p1), field('Repeat password', p2)), h('p', { style: 'color:var(--dim);font-size:13px' }, 'You need this password each time you sign. It cannot be recovered.')],
    actions: [{ label: 'Cancel' }, { label: 'Create ID', kind: 'pri', run: async () => {
      if (!name.value.trim()) throw new Error('Enter your name');
      if (p1.value.length < 6) throw new Error('Use at least 6 characters for the password');
      if (p1.value !== p2.value) throw new Error('The passwords do not match');
      return api('ids', { Name: name.value.trim(), Email: mail.value.trim(), Org: org.value.trim(), Password: p1.value });
    } }],
  }));
}
export async function importID() {
  const l = await pickOpen({ title: 'Choose a digital ID (.p12 or .pfx)' });
  if (!l?.length) return;
  const pw = h('input', { type: 'password' });
  return dialog('Unlock the digital ID', l[0].split('/').pop(), () => ({ body: field('Password of the file', pw), actions: [{ label: 'Cancel' }, { label: 'Add ID', kind: 'pri', run: async () => api('ids', { Blob: await blobFromPath(l[0]), Password: pw.value }) }] }));
}
export async function manageIDs() {
  const box = h('div', { class: 'order' });
  const load = async () => {
    const l = await api('ids');
    box.replaceChildren(...(l?.length ? l.map((d) => h('div', { class: 'row' }, icon('badge-check'), h('div', {}, h('p', {}, h('b', {}, d.name)), h('small', {}, idLine(d))), h('span', { class: 'act', style: 'opacity:1' }, iconBtn('trash-2', 'Delete this ID', async () => {
      if (await confirmBox('Delete this digital ID?', `“${d.name}” cannot sign anything afterwards unless you have another copy. Documents already signed stay signed.`, 'Delete ID', true)) { await api('ids/' + d.id, undefined, { method: 'DELETE' }); load(); }
    }, { type: 'button' })))) : [h('div', { class: 'empty' }, icon('badge-check'), 'No digital IDs yet')]));
  };
  await load();
  return dialog('Digital IDs', 'Used for certificate signatures. Kept on this computer, protected by their passwords.', () => ({ body: box, actions: [
    { label: 'Import', icon: 'upload', run: async () => { await importID(); await load(); } }, { label: 'Create new', kind: 'pri', run: async () => { await newID(); await load(); } }] }));
}

function appearance(p, rect, id, reason, sig) {
  const r = rectDisp(p, rect), W = r[2] - r[0], H = r[3] - r[1], k = Math.min(6, 1800 / Math.max(W, H));
  const c = h('canvas', { width: Math.round(W * k), height: Math.round(H * k) }), x = c.getContext('2d');
  x.scale(k, k);
  x.fillStyle = '#ffffff'; x.fillRect(0, 0, W, H);
  x.strokeStyle = '#0b6b50'; x.lineWidth = 0.8; x.strokeRect(0.4, 0.4, W - 0.8, H - 0.8);
  const split = W > H * 1.6, lw = split ? W * 0.46 : W, lh = split ? H : H * 0.5;
  if (sig) { const f = Math.min((lw - 8) / sig.width, (lh - 6) / sig.height); x.drawImage(sig, (lw - sig.width * f) / 2, (lh - sig.height * f) / 2, sig.width * f, sig.height * f); }
  else { let z = lh * 0.5; x.font = `700 ${z}px QSerif`; const w = x.measureText(id.name).width; if (w > lw - 10) z *= (lw - 10) / w; x.font = `700 ${z}px QSerif`; x.fillStyle = '#14231e'; x.textAlign = 'center'; x.textBaseline = 'middle'; x.fillText(id.name, lw / 2, lh / 2); }
  const lines = ['Digitally signed by', id.name, new Date().toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }), reason].filter(Boolean);
  const bx = split ? lw + 4 : 6, by = split ? 0 : lh, bw = W - bx - 5, bh = H - by;
  let z = Math.min(9, (bh - 6) / (lines.length * 1.25));
  x.textAlign = 'left'; x.textBaseline = 'top'; x.fillStyle = '#33423c';
  x.font = `${z}px QSans`;
  const wid = Math.max(...lines.map((l) => x.measureText(l).width));
  if (wid > bw) { z *= bw / wid; }
  lines.forEach((l, i) => { x.font = `${i === 1 ? '700 ' : ''}${z}px QSans`; x.fillText(l, bx, by + (bh - lines.length * z * 1.25) / 2 + i * z * 1.25, bw); });
  if (!p.rotate) return c;
  const q = p.rotate % 180, o = h('canvas', { width: q ? c.height : c.width, height: q ? c.width : c.height }), y = o.getContext('2d');
  y.translate(o.width / 2, o.height / 2); y.rotate((-p.rotate * Math.PI) / 180); y.drawImage(c, -c.width / 2, -c.height / 2);
  return o;
}

export async function certSign(area) {
  await finishEdit();
  const t = app.tab;
  let ids = await api('ids') || [];
  if (!ids.length) { if (!(await newID())) return; ids = await api('ids'); }
  const who = select(ids.map((d) => [d.id, `${d.name} (${d.selfSigned ? 'your own ID' : d.issuer})`]), ids[0].id);
  const pw = h('input', { type: 'password', autofocus: '' }), reason = select([['', 'No reason'], ['I approve this document', 'I approve this document'], ['I am the author', 'I am the author'], ['I have reviewed this document', 'I have reviewed this document'], ['I agree to the terms', 'I agree to the terms']], '');
  const place = h('input', { type: 'text' }), hand = check('Show my handwritten signature', sigList().length > 0), cert = check('Lock after signing', false, 'Marks any later change as breaking the signature.');
  const stamp = check('Add a trusted time stamp', false, 'Asks freetsa.org to confirm the time. Only a fingerprint of the document is sent.');
  const res = await dialog('Sign with your digital ID', t.v.path ? 'The signed version is saved as a file, and this one opens in its place.' : null, () => ({
    body: [field('Digital ID', who), field('Password', pw), h('div', { class: 'two' }, field('Reason', reason), field('Place (optional)', place)), sigList().length > 0 && area && hand, cert, stamp],
    actions: [{ label: 'Cancel' }, { label: 'Sign and save', kind: 'pri', icon: 'badge-check', run: async () => {
      if (!pw.value) throw new Error('Enter the password of your digital ID');
      const id = ids.find((d) => d.id === who.value);
      const path = await pickSave('Save signed document', `${dirOf(t.v.path) || ''}${stem(t.v.name)}-signed.pdf`);
      if (!path) return undefined;
      let image = '';
      if (area) {
        await document.fonts.load('12px QSans'); await document.fonts.load('700 12px QSans'); await document.fonts.load('700 12px QSerif');
        const s = hand.input.checked && sigList()[0] && (await createImageBitmap(dataBlob(sigList()[0].png)));
        image = await upload(await toBlob(appearance(t.v.pages[area.page], area.rect, id, reason.value, s)));
      }
      await t.chain;
      return busy('Signing', () => api(`doc/${t.id}/sign`, { id: id.id, password: pw.value, reason: reason.value, location: place.value.trim(), tsa: stamp.input.checked ? 'https://freetsa.org/tsr' : '', certify: cert.input.checked, page: area?.page || 0, rect: area?.rect || [0, 0, 0, 0], image, path }));
    } }],
  }));
  if (!res) return;
  adopt(t, res);
  toast('Signed and saved as ' + res.name);
  emit('panel', 'signatures');
}
