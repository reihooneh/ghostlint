import { GHOSTS } from '../data/ghosts.js';
import { check } from '../engine/client.js';
import { $, el } from '../ui/dom.js';
import { markNav } from '../ui/nav.js';

markNav();
const guide = $('#guide');

(async () => {
  for (const g of GHOSTS) {
    const result = el('div', {}, el('p', { class: 'status', text: 'checking…' }));
    guide.append(el('article', { class: 'card guide-item', id: g.id, 'aria-labelledby': `h-${g.id}` },
      el('div', {},
        el('h2', { id: `h-${g.id}` }, el('span', { class: 'glyph', 'aria-hidden': 'true', text: g.glyph }), ' ', g.name),
        el('p', { class: 'muted', text: g.short }),
        el('pre', {}, el('code', { text: g.yaml }))),
      result));
    const res = await check(g.yaml);
    result.replaceChildren();
    if (!res.ok) { result.append(el('p', { class: 'errors', text: res.errors.map((e) => e.msg).join(' ') })); continue; }
    const f = res.report.findings.find((x) => x.kind === g.id) ?? res.report.findings[0];
    if (!f) { result.append(el('p', { text: 'No ghost found.' })); continue; }
    result.append(el('span', { class: `sev sev-${f.severity}`, text: f.severity }), el('h3', { text: f.title }), el('p', { class: 'muted small', text: f.detail }));
    if (f.trace?.length) {
      const list = el('ol', { class: 'mini-trace' });
      f.trace.slice(1).forEach((s) => {
        const did = (s.runs ?? []).flatMap((r) => r.did.map((d) => `${r.automation}: ${d}`));
        list.append(el('li', {}, s.event, did.length ? el('small', { text: did.slice(0, 4).join(' · ') + (did.length > 4 ? ' · …' : '') }) : null));
      });
      result.append(list);
    }
  }
  if (location.hash) document.querySelector(location.hash.replace(/[^#a-z]/g, ''))?.scrollIntoView();
})();
