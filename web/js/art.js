// The things in the tray: instruments that stand in it, and paper slips that
// show what a tool leaves behind. Both are drawn in the tool's current colour.
import { s } from './util.js';

const EDGE = '#0000002e', SHINE = '#ffffff66';
const barrel = (x, w, y, fill) => `<path d="M${x} ${y}h${w}v60h-${w}z" fill="${fill}"/><path d="M${x + w * 0.68} ${y}h${w * 0.32}v60h-${w * 0.32}z" fill="${EDGE}"/><path d="M${x + w * 0.16} ${y}h${w * 0.14}v60h-${w * 0.14}z" fill="${SHINE}"/>`;
const slip = (inner) => `<path d="M3 6h27l7 7v55H3z" fill="#fff"/><path d="M30 6l7 7h-7z" fill="#c9d8d1"/>${inner}`;
const word = (line) => slip(`<text x="19" y="28" text-anchor="middle" font-family="QSans" font-weight="700" font-size="16" fill="#14231e">ab</text>${line}`);
const shape = (d) => slip(`<path d="${d}" fill="none" stroke="var(--c)" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/>`);

const ART = {
  highlight: `<path d="M14 14V6l12-4v12z" fill="var(--c)"/><path d="M10 24l3-10h14l3 10z" fill="#33423c"/>${barrel(8, 24, 24, 'var(--c)')}<path d="M8 32h24v4H8z" fill="#33423c"/>`,
  pen: `<path d="M18.8 9L20 1l1.2 8z" fill="#9fb3ab"/><path d="M13 25l4.5-17h5L27 25z" fill="var(--c)"/><path d="M22 8h.5L27 25h-4z" fill="${EDGE}"/>${barrel(12, 16, 25, '#f4f7f5')}<path d="M12 31h16v3H12z" fill="var(--c)"/>`,
  pencil: `<path d="M11 25L20 2l9 23z" fill="#f2d3a4"/><path d="M17.2 9L20 2l2.8 7z" fill="var(--c)"/>${barrel(11, 18, 25, '#ef9f2e')}<path d="M11 25l3 3 3-3 3 3 3-3 3 3 3-3v5H11z" fill="#ef9f2e"/>`,
  marker: `<path d="M14 15c0-9 3-12 6-12s6 3 6 12z" fill="var(--c)"/><path d="M9 25l3-10h16l3 10z" fill="#dfe8e4"/>${barrel(6, 28, 25, '#f4f7f5')}<path d="M6 30h28v9H6z" fill="var(--c)"/>`,
  eraser: `<path d="M8 26V12q0-6 6-6h12q6 0 6 6v14z" fill="#f4a6a6"/><path d="M26 6q6 0 6 6v14h-6z" fill="${EDGE}"/>${barrel(7, 26, 24, '#2f6fb3')}<path d="M7 30h26v4H7z" fill="#fff"/>`,
  stamp: `<circle cx="20" cy="11" r="8" fill="#c98645"/><path d="M20 3a8 8 0 010 16z" fill="${EDGE}"/><path d="M17 18h6l2 12H15z" fill="#a96c32"/><path d="M5 30h30v7H5z" fill="#c98645"/><path d="M4 37h32v5H4z" fill="var(--c)"/>`,
  signature: `<path d="M20 1l7 17-4 9h-6l-4-9z" fill="#e9c25a"/><path d="M20 1l7 17-4 9h-3z" fill="${EDGE}"/><path d="M20 3v13" stroke="#5b4512"/><circle cx="20" cy="17" r="1.8" fill="#5b4512"/>${barrel(12, 16, 27, '#1b3f8b')}<path d="M12 27h16v3H12z" fill="#e9c25a"/>`,
  underline: word('<path d="M8 34h22" stroke="var(--c)" stroke-width="2.6"/>'),
  strike: word('<path d="M7 23h24" stroke="var(--c)" stroke-width="2.6"/>'),
  squiggly: word('<path d="M8 34q2.7-4 5.5 0t5.5 0 5.5 0 5.5 0" fill="none" stroke="var(--c)" stroke-width="2.2"/>'),
  text: slip('<text x="17" y="31" text-anchor="middle" font-family="QSerif" font-weight="700" font-size="21" fill="var(--c)">A</text><path d="M29 16v17" stroke="#0b6b50" stroke-width="1.8"/>'),
  note: '<path d="M4 7h32v60H4z" fill="var(--c)"/><path d="M4 7h32v6H4z" fill="#0000001f"/><path d="M10 21h20M10 27h20M10 33h12" stroke="#14231e99" stroke-width="2"/>',
  rect: shape('M9 18h20v16H9z'),
  ellipse: shape('M19 17a10 8.5 0 100 17 10 8.5 0 000-17z'),
  line: shape('M10 34l18-16'),
  arrow: shape('M10 34l18-16m-9 0h9v9'),
};

/** The picture for a tool, or null when it only has an icon. */
export function art(tool, color) {
  if (!ART[tool]) return null;
  const e = s('svg', { viewBox: '0 0 40 60', 'aria-hidden': 'true', style: `--c:${color || '#14231e'}` });
  e.innerHTML = ART[tool]; // fixed drawings from this file
  return e;
}
