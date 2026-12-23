// "What do you want to do?": finds any job from everyday words, so nobody has
// to know which section a tool lives in.
import { h, icon } from './util.js';
import { label as keyLabel } from './keys.js';

const FILLER = new Set('a an the my this that it to i want need how do can you of in on for with from and or some please pdf file document'.split(' '));
const words = (t) => t.toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '').split(/[^\p{L}\p{N}]+/u).filter(Boolean);

/** Jobs that fit what was typed, best first. */
export function rank(jobs, text) {
  const all = words(text), q = all.filter((w) => !FILLER.has(w));
  if (!q.length) return all.length ? [] : jobs.filter((j) => j.top);
  return jobs.map((j) => {
    const name = words(j.name), more = words(j.also);
    let score = 0;
    for (const w of q) {
      const stem = w.replace(/(ing|ed|es|s)$/, '');
      const hit = (l) => (l.includes(w) ? 3 : l.some((x) => x.startsWith(w)) ? 2 : stem.length > 2 && l.some((x) => x.startsWith(stem)) ? 1 : 0);
      const n = hit(name) * 2, m = hit(more);
      if (!n && !m) return null;
      score += Math.max(n, m);
    }
    return { j, score };
  }).filter(Boolean).sort((a, b) => b.score - a.score).map((x) => x.j);
}

/** Opens the box. find(text) looks for words in the document; null without one. */
export function ask(jobs, find) {
  const input = h('input', { type: 'text', id: 'askText', role: 'combobox', 'aria-expanded': 'true', 'aria-controls': 'askList', 'aria-label': 'What do you want to do?', placeholder: 'What do you want to do?', autocomplete: 'off', spellcheck: 'false' });
  const list = h('div', { id: 'askList', role: 'listbox' });
  const d = h('dialog', { class: 'ask' }, h('div', { class: 'askIn' }, icon('search'), input), list);
  let rows = [], at = 0;
  const pick = (j) => { d.close(); j.run(); };
  const mark = () => rows.forEach((r, i) => { r.setAttribute('aria-selected', String(i === at)); if (i === at) { input.setAttribute('aria-activedescendant', r.id); r.scrollIntoView({ block: 'nearest' }); } });
  const draw = () => {
    const t = input.value.trim(), found = rank(jobs, t).slice(0, 8);
    if (t && find) found.push({ icon: 'file-text', name: `Find “${t}” in this document`, run: () => find(t) });
    at = 0;
    rows = found.map((j, i) => h('button', { type: 'button', role: 'option', id: 'ask' + i, tabindex: '-1', onclick: () => pick(j), onmousemove: () => { if (at !== i) { at = i; mark(); } } }, icon(j.icon), h('span', {}, j.name), j.key && h('kbd', {}, keyLabel(j.key))));
    list.replaceChildren(...(rows.length ? rows : [h('p', {}, 'Nothing fits those words. Try “sign”, “password” or “delete page”.')]));
    mark();
  };
  input.addEventListener('input', draw);
  d.addEventListener('keydown', (e) => {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (step && rows.length) { e.preventDefault(); at = (at + step + rows.length) % rows.length; mark(); }
    if (e.key === 'Enter' && !e.isComposing) { e.preventDefault(); rows[at]?.click(); }
  });
  d.addEventListener('click', (e) => e.target === d && d.close());
  d.addEventListener('close', () => d.remove());
  document.body.append(d);
  draw();
  d.showModal();
  input.focus();
}
