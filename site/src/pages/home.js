import { EXAMPLES, GHOSTS } from '../data/ghosts.js';
import { check } from '../engine/client.js';
import { createHouse } from '../ui/house3d.js';
import { $, el } from '../ui/dom.js';
import { markNav } from '../ui/nav.js';
import { prefersReducedMotion } from '../ui/dom.js';

markNav();

const grid = $('#ghost-grid');
for (const g of GHOSTS) {
  grid.append(el('a', { class: 'card ghost-card', href: `ghosts.html#${g.id}` },
    el('h3', {}, el('span', { class: 'glyph', 'aria-hidden': 'true', text: g.glyph }), g.name),
    el('p', { text: g.short })));
}

const house = createHouse($('#hero-house'), { autoRotate: true, label: 'A doll’s house replaying how the front door is left unlocked' });
const haunted = EXAMPLES.find((x) => x.id === 'haunted').yaml;
check(haunted).then((res) => {
  const caption = $('#hero-step');
  if (!res.ok) { caption.textContent = 'could not run the checker'; return; }
  house.setEntities(res.entities);
  const f = res.report.findings.find((x) => x.kind === 'never') ?? res.report.findings.find((x) => x.trace);
  if (!f) return;
  let i = 0;
  const show = () => {
    const step = f.trace[i];
    house.show(step.state.values);
    caption.textContent = `step ${i} · ${i === 0 ? 'a quiet house' : step.event}`;
  };
  show();
  if (prefersReducedMotion()) { i = f.trace.length - 1; show(); return; }
  setInterval(() => { i = (i + 1) % f.trace.length; show(); }, 1800);
});
