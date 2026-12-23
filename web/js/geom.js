// Two coordinate systems meet here. "User" is PDF space (y up, before page
// rotation). "Display" is what you see, in points, y down from the top left.
export function toDisp(p, x, y) {
  const [x0, y0, x1, y1] = p.box;
  switch (p.rotate) {
    case 90: return [y - y0, x - x0];
    case 180: return [x1 - x, y - y0];
    case 270: return [y1 - y, x1 - x];
    default: return [x - x0, y1 - y];
  }
}
export function toUser(p, x, y) {
  const [x0, y0, x1, y1] = p.box;
  switch (p.rotate) {
    case 90: return [x0 + y, y0 + x];
    case 180: return [x1 - x, y0 + y];
    case 270: return [x1 - y, y1 - x];
    default: return [x0 + x, y1 - y];
  }
}
export const norm = (a, b, c, d) => [Math.min(a, c), Math.min(b, d), Math.max(a, c), Math.max(b, d)];
export const rectDisp = (p, r) => norm(...toDisp(p, r[0], r[1]), ...toDisp(p, r[2], r[3]));
export const rectUser = (p, r) => norm(...toUser(p, r[0], r[1]), ...toUser(p, r[2], r[3]));
// SVG matrix for a page's user space.
export function userMatrix(p) {
  const [e, f] = toDisp(p, 0, 0), [a, b] = toDisp(p, 1, 0), [c, d] = toDisp(p, 0, 1);
  return `matrix(${a - e} ${b - f} ${c - e} ${d - f} ${e} ${f})`;
}
// Quad TL TR BL BR in user space from a display rectangle.
export const quadUser = (p, r) => [...toUser(p, r[0], r[1]), ...toUser(p, r[2], r[1]), ...toUser(p, r[0], r[3]), ...toUser(p, r[2], r[3])];

export const mapPts = (pts, fn) => { const o = []; for (let i = 0; i < pts.length; i += 2) o.push(...fn(pts[i], pts[i + 1])); return o; };
export function bboxOf(list) {
  let b = [Infinity, Infinity, -Infinity, -Infinity];
  for (const p of list) for (let i = 0; i < p.length; i += 2) b = [Math.min(b[0], p[i]), Math.min(b[1], p[i + 1]), Math.max(b[2], p[i]), Math.max(b[3], p[i + 1])];
  return b;
}
const geo = (a) => [...(a.quads || []), ...(a.strokes || []), ...(a.outline || []), ...(a.points ? [a.points] : [])];
export const bounds = (a) => a.rect || bboxOf(geo(a));
export const inkType = (t) => t === 'pen' || t === 'pencil' || t === 'marker';
export const quadType = (t) => t === 'highlight' || t === 'underline' || t === 'strike' || t === 'squiggly';

// Copy of an annotation with every coordinate mapped (axis-aligned maps only).
export function warp(a, fn) {
  const o = { ...a };
  if (a.rect) o.rect = norm(...fn(a.rect[0], a.rect[1]), ...fn(a.rect[2], a.rect[3]));
  if (a.points) o.points = mapPts(a.points, fn);
  if (a.strokes) o.strokes = a.strokes.map((s) => mapPts(s, fn));
  if (a.outline) o.outline = a.outline.map((s) => mapPts(s, fn));
  if (a.quads) o.quads = a.quads.map((s) => mapPts(s, fn));
  return o;
}

// Text selection: characters from a to b as display rectangles, one per line.
export function lineRects(p, t, a, b) {
  const out = [];
  let c = null;
  for (let i = Math.max(0, Math.min(a, b)); i <= Math.max(a, b) && i < t.chars.length; i++) {
    const q = t.boxes.slice(4 * i, 4 * i + 4);
    if (q[2] <= q[0] || q[3] <= q[1]) continue;
    const r = rectDisp(p, q);
    if (c && Math.min(c[3], r[3]) - Math.max(c[1], r[1]) > 0.4 * Math.min(c[3] - c[1], r[3] - r[1]) && r[0] - c[2] < 60) c = Object.assign(c, [Math.min(c[0], r[0]), Math.min(c[1], r[1]), Math.max(c[2], r[2]), Math.max(c[3], r[3])]);
    else out.push((c = r));
  }
  return out;
}
export function charAt(p, t, x, y, near) {
  let best = -1, bd = near ? 1e9 : 3;
  for (let i = 0; i < t.chars.length; i++) {
    const q = t.boxes.slice(4 * i, 4 * i + 4);
    if (q[2] <= q[0]) continue;
    const r = rectDisp(p, q);
    const dx = Math.max(r[0] - x, 0, x - r[2]), dy = Math.max(r[1] - y, 0, y - r[3]);
    const d = near ? dx + dy * 6 : Math.max(dx, dy);
    if (d < bd) { bd = d; best = i; if (!d) break; }
  }
  return best;
}
