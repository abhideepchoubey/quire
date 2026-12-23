// Draws annotations as SVG. Geometry mirrors internal/pdfx/annot.go, which
// writes the same shapes into the PDF; change both together.
import { s } from './util.js';
import { bounds } from './geom.js';

const PAD = 4, STEP = 1.2, FIRST = 0.93;
export const FAMILY = { sans: 'QSans', serif: 'QSerif', mono: 'QMono' };
const ctx = document.createElement('canvas').getContext('2d');

export function measure(t, a) {
  ctx.font = `${a.italic ? 'italic ' : ''}${a.bold ? '700 ' : ''}100px ${FAMILY[a.family] || 'QSans'}, sans-serif`;
  return (ctx.measureText(t).width * a.size) / 100;
}
export function wrap(a, width) {
  const out = [], w = width - PAD * 2;
  for (const para of (a.text || '').split('\n')) {
    let line = '';
    for (let word of para.split(/(?<= )/)) {
      if (measure((line + word).trimEnd(), a) <= w) { line += word; continue; }
      if (line) out.push(line.trimEnd());
      line = '';
      while (measure(word.trimEnd(), a) > w && word.length > 1) { // break overlong words
        let k = word.length - 1;
        while (k > 1 && measure(word.slice(0, k), a) > w) k--;
        out.push(word.slice(0, k));
        word = word.slice(k);
      }
      line = word;
    }
    out.push(line.trimEnd());
  }
  return out;
}
export const textHeight = (a) => PAD * 2 + a.size * STEP * Math.max(1, a.lines.length);
// Scripts the embedded fonts cannot draw are stored as a picture instead.
export const exotic = (t) => /[^\u0000-\u024f\u02b0-\u052f\u1e00-\u1eff\u1f00-\u1fff\u2010-\u2044\u20a0-\u20bf\u2116\u2122\u2190-\u2195\u2202-\u2265]/.test(t);

const n = (v) => +v.toFixed(3);
function smooth(p) {
  const c = p.length / 2;
  let d = `M${n(p[0])} ${n(p[1])}`;
  if (c === 1) return d + `l.01 0`;
  for (let i = 1; i < c - 1; i++) d += `Q${n(p[2 * i])} ${n(p[2 * i + 1])} ${n((p[2 * i] + p[2 * i + 2]) / 2)} ${n((p[2 * i + 1] + p[2 * i + 3]) / 2)}`;
  return d + `L${n(p[2 * c - 2])} ${n(p[2 * c - 1])}`;
}
const poly = (p) => 'M' + p.reduce((t, v, i) => t + (i ? (i % 2 ? ' ' : 'L') : '') + n(v), '') + 'Z';

// Pencil strokes swell and taper; the outline is what gets filled.
export function pencilOutline(p, w) {
  const c = p.length / 2;
  if (c < 2) return [[p[0] - w / 2, p[1] - w / 2, p[0] + w / 2, p[1] - w / 2, p[0] + w / 2, p[1] + w / 2, p[0] - w / 2, p[1] + w / 2]];
  const L = [], R = [];
  let r = w * 0.35;
  for (let i = 0; i < c; i++) {
    const a = Math.max(0, i - 1), b = Math.min(c - 1, i + 1);
    let dx = p[2 * b] - p[2 * a], dy = p[2 * b + 1] - p[2 * a + 1];
    const len = Math.hypot(dx, dy) || 1, step = len / (b - a);
    dx /= len; dy /= len;
    const want = (w / 2) * Math.max(0.5, 1.15 - step / 26) * (i < 2 || i > c - 3 ? 0.55 : 1) * (1 + 0.1 * Math.sin(i * 1.7));
    r += (want - r) * 0.5;
    L.push(p[2 * i] - dy * r, p[2 * i + 1] + dx * r);
    R.unshift(p[2 * i] + dy * r, p[2 * i + 1] - dx * r);
  }
  // R was unshifted pairwise, so it already runs backwards with x before y
  return [[...L, ...R]];
}

export function frame(a) {
  const r = a.rect;
  switch (a.rot || 0) {
    case 90: return `matrix(0 1 1 0 ${r[0]} ${r[1]})`;
    case 180: return `matrix(-1 0 0 1 ${r[2]} ${r[1]})`;
    case 270: return `matrix(0 -1 -1 0 ${r[2]} ${r[3]})`;
    default: return `matrix(1 0 0 -1 ${r[0]} ${r[3]})`;
  }
}
const pt = (q, t) => [q[4] + (q[0] - q[4]) * t, q[5] + (q[1] - q[5]) * t, q[6] + (q[2] - q[6]) * t, q[7] + (q[3] - q[7]) * t];

export function draw(a, asset) {
  const g = s('g', { class: 'ann', 'data-id': a.id });
  if (a.opacity && a.opacity < 1) g.setAttribute('opacity', a.opacity);
  const add = (t, o) => { const e = s(t, o); g.append(e); return e; };
  const lw = a.width || 1;
  switch (a.type) {
    case 'highlight':
      g.style.mixBlendMode = 'multiply';
      for (const q of a.quads) add('path', { d: `M${q[0]} ${q[1]}L${q[2]} ${q[3]}L${q[6]} ${q[7]}L${q[4]} ${q[5]}Z`, fill: a.color });
      break;
    case 'underline': case 'strike': case 'squiggly':
      for (const q of a.quads) {
        const H = Math.hypot(q[0] - q[4], q[1] - q[5]);
        add('path', { d: `M${q[0]} ${q[1]}L${q[2]} ${q[3]}L${q[6]} ${q[7]}L${q[4]} ${q[5]}Z`, fill: 'transparent' });
        if (a.type === 'squiggly') {
          const [lx, ly, hx, hy] = pt(q, 0.02), [ux, uy] = pt(q, 0.14), k = Math.max(2, Math.floor(Math.hypot(hx - lx, hy - ly) / Math.max(H * 0.13, 0.8)));
          let d = `M${lx} ${ly}`;
          for (let i = 1; i <= k; i++) d += `L${n(lx + ((hx - lx) * i) / k + (i % 2 ? ux - lx : 0))} ${n(ly + ((hy - ly) * i) / k + (i % 2 ? uy - ly : 0))}`;
          add('path', { d, fill: 'none', stroke: a.color, 'stroke-width': Math.max(H * 0.05, 0.5), 'stroke-linejoin': 'round' });
        } else {
          const [x1, y1, x2, y2] = pt(q, a.type === 'strike' ? 0.42 : 0.08);
          add('path', { d: `M${x1} ${y1}L${x2} ${y2}`, stroke: a.color, 'stroke-width': Math.max(H * 0.065, 0.6) });
        }
      }
      break;
    case 'pen': case 'pencil': case 'marker':
      if (a.type === 'marker') g.style.mixBlendMode = 'multiply';
      if (a.outline?.length) for (const o of a.outline) add('path', { d: poly(o), fill: a.color });
      else for (const p of a.strokes) add('path', { d: smooth(p), fill: 'none', stroke: a.color, 'stroke-width': lw, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' });
      break;
    case 'rect': case 'ellipse': {
      const [x0, y0, x1, y1] = a.rect, W = Math.max(x1 - x0 - lw, 0.1), H = Math.max(y1 - y0 - lw, 0.1);
      const o = { fill: a.fill || 'none', stroke: a.color, 'stroke-width': lw, 'stroke-dasharray': a.dash ? `${lw * 3} ${lw * 2}` : null, 'pointer-events': 'visible' };
      if (a.type === 'rect') add('rect', { x: x0 + lw / 2, y: y0 + lw / 2, width: W, height: H, ...o });
      else add('ellipse', { cx: (x0 + x1) / 2, cy: (y0 + y1) / 2, rx: W / 2, ry: H / 2, ...o });
      break;
    }
    case 'line': {
      const [x1, y1, x, y] = a.points, an = Math.atan2(y - y1, x - x1), c = Math.cos(an), k = Math.sin(an), L = lw * 3 + 4;
      const x2 = a.arrow ? x - c * L * 0.8 : x, y2 = a.arrow ? y - k * L * 0.8 : y;
      add('path', { d: `M${x1} ${y1}L${x} ${y}`, stroke: 'transparent', 'stroke-width': Math.max(lw, 10) });
      add('path', { d: `M${x1} ${y1}L${x2} ${y2}`, stroke: a.color, 'stroke-width': lw, 'stroke-dasharray': a.dash ? `${lw * 3} ${lw * 2}` : null });
      if (a.arrow) add('path', { d: `M${x} ${y}L${x - c * L - k * L * 0.45} ${y - k * L + c * L * 0.45}L${x - c * L + k * L * 0.45} ${y - k * L - c * L * 0.45}Z`, fill: a.color });
      break;
    }
    case 'link': case 'redact': {
      const [x0, y0, x1, y1] = a.rect;
      add('rect', a.type === 'link' ? { x: x0, y: y0, width: x1 - x0, height: y1 - y0, fill: '#2f8fd31c', stroke: '#2f8fd3', 'stroke-width': 0.8 }
        : { x: x0 + 0.5, y: y0 + 0.5, width: x1 - x0 - 1, height: y1 - y0 - 1, fill: '#cc1a1a22', stroke: '#cc1a1a', 'stroke-width': 1 });
      break;
    }
    default: framed(g, a, asset);
  }
  return g;
}

function framed(g, a, asset) {
  let W = a.rect[2] - a.rect[0], H = a.rect[3] - a.rect[1];
  if ((a.rot || 0) % 180) [W, H] = [H, W];
  const f = s('g', { transform: frame(a) });
  g.append(f);
  const add = (t, o) => f.append(s(t, o));
  switch (a.type) {
    case 'text':
      add('rect', { width: W, height: H, fill: a.fill || 'transparent' });
      if (a.width) add('rect', { x: a.width / 2, y: a.width / 2, width: Math.max(0, W - a.width), height: Math.max(0, H - a.width), fill: 'none', stroke: a.color, 'stroke-width': a.width });
      if (a.asset) { add('image', { href: asset(a.asset), width: W, height: H, preserveAspectRatio: 'none' }); break; }
      (a.lines || a.text.split('\n')).forEach((l, i) => add('text', {
        x: a.align === 'center' ? W / 2 : a.align === 'right' ? W - PAD : PAD, y: PAD + a.size * (FIRST + STEP * i), 'text-anchor': { center: 'middle', right: 'end' }[a.align] || 'start',
        'font-family': FAMILY[a.family] || 'QSans', 'font-size': a.size, 'font-weight': a.bold ? 700 : 400, 'font-style': a.italic ? 'italic' : 'normal', fill: a.color, 'xml:space': 'preserve', text: l,
      }));
      break;
    case 'stamp': {
      const lw = Math.max(1.2, H * 0.05), z = Math.min(H * 0.52, (W - H * 0.5) / Math.max(measure(a.text, { size: 1, bold: true }), 0.1));
      add('rect', { x: lw / 2, y: lw / 2, width: W - lw, height: H - lw, rx: H * 0.16, fill: 'transparent', stroke: a.color, 'stroke-width': lw });
      add('text', { x: W / 2, y: H / 2 + z * 0.355, 'text-anchor': 'middle', 'font-family': 'QSans', 'font-weight': 700, 'font-size': z, fill: a.color, text: a.text });
      break;
    }
    case 'mark': {
      const o = { stroke: a.color, fill: 'none', 'stroke-width': Math.max(1, Math.min(W, H) * 0.12), 'stroke-linecap': 'round', 'stroke-linejoin': 'round' };
      add('rect', { width: W, height: H, fill: 'transparent' });
      if (a.kind === 'cross') add('path', { d: `M${W * 0.2} ${H * 0.8}L${W * 0.8} ${H * 0.2}M${W * 0.2} ${H * 0.2}L${W * 0.8} ${H * 0.8}`, ...o });
      else if (a.kind === 'dot') add('ellipse', { cx: W / 2, cy: H / 2, rx: W / 4, ry: H / 4, fill: a.color });
      else add('path', { d: `M${W * 0.15} ${H * 0.5}L${W * 0.4} ${H * 0.78}L${W * 0.85} ${H * 0.2}`, ...o });
      break;
    }
    case 'note': {
      const Y = (v) => H * (1 - v);
      add('path', { d: `M${W * 0.06} ${Y(0.94)}L${W * 0.94} ${Y(0.94)}L${W * 0.94} ${Y(0.28)}L${W * 0.48} ${Y(0.28)}L${W * 0.26} ${Y(0.06)}L${W * 0.26} ${Y(0.28)}L${W * 0.06} ${Y(0.28)}Z`, fill: a.color, stroke: '#404547', 'stroke-width': 0.8 });
      add('path', { d: `M${W * 0.24} ${Y(0.72)}L${W * 0.76} ${Y(0.72)}M${W * 0.24} ${Y(0.5)}L${W * 0.6} ${Y(0.5)}`, stroke: '#404547', 'stroke-width': 0.8 });
      break;
    }
    case 'image':
      add('image', { href: asset(a.asset), width: W, height: H, preserveAspectRatio: 'none' });
  }
}

export const NAMES = { highlight: ['Highlight', 'highlighter'], underline: ['Underline', 'underline'], strike: ['Strikethrough', 'strikethrough'], squiggly: ['Squiggly line', 'waves'], pen: ['Pen', 'pen'], pencil: ['Pencil', 'pencil'], marker: ['Marker', 'paintbrush'], rect: ['Rectangle', 'square'], ellipse: ['Ellipse', 'circle'], line: ['Line', 'minus'], text: ['Text box', 'type'], note: ['Note', 'sticky-note'], stamp: ['Stamp', 'stamp'], image: ['Picture', 'image'], mark: ['Mark', 'check'], link: ['Link', 'link'], redact: ['Redaction', 'eye-off'] };
export { bounds };
