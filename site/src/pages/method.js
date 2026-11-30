import { EXAMPLES } from '../data/ghosts.js';
import { check } from '../engine/client.js';
import { $, el, svg, clear } from '../ui/dom.js';
import { markNav } from '../ui/nav.js';

markNav();

const short = { 'binary_sensor.hall_motion': 'motion', 'light.hall': 'light' };

check(EXAMPLES.find((x) => x.id === 'motion').yaml).then((res) => {
  const host = clear($('#graph'));
  if (!res.ok || !res.report.graph) { host.append(el('p', { text: 'Could not draw the graph.' })); return; }
  const { nodes, edges } = res.report.graph;
  const ghost = res.report.findings.find((f) => f.path?.length);
  const onPath = new Set(ghost?.path ?? []);
  const pathEdges = new Set();
  (ghost?.path ?? []).forEach((id, i, a) => { if (i > 0) pathEdges.add(`${a[i - 1]}>${id}`); });

  const depthMax = Math.max(...nodes.map((n) => n.depth));
  const cols = Array.from({ length: depthMax + 1 }, () => []);
  nodes.forEach((n, i) => cols[n.depth].push(i));
  const W = 860;
  const rowsMax = Math.max(...cols.map((c) => c.length));
  const H = Math.max(200, rowsMax * 84 + 30);
  const pos = [];
  cols.forEach((c, d) => c.forEach((id, k) => {
    pos[id] = { x: 56 + d * ((W - 112) / Math.max(1, depthMax)), y: (H / (c.length + 1)) * (k + 1) };
  }));
  const root = svg('svg', { viewBox: `0 0 ${W} ${H}`, class: 'graph', role: 'img', 'aria-label': `State graph with ${nodes.length} situations; the highlighted path leads to a dropped trigger` });
  for (const e of edges) {
    const a = pos[e.from];
    const b = pos[e.to];
    const bend = e.from === e.to ? 0 : (b.x < a.x ? 60 : 18);
    const mx = (a.x + b.x) / 2;
    const my = (a.y + b.y) / 2 - bend;
    root.append(svg('path', { d: `M${a.x} ${a.y}Q${mx} ${my} ${b.x} ${b.y}`, class: `g-edge${pathEdges.has(`${e.from}>${e.to}`) ? ' on-path' : ''}` },
      svg('title', { text: e.event })));
  }
  nodes.forEach((n, i) => {
    const p = pos[i];
    const g = svg('g', {});
    g.append(svg('title', { text: Object.entries(n.values).map(([k, v]) => `${k}: ${v}`).join(', ') }));
    const lines = Object.entries(n.values).map(([k, v]) => `${short[k] ?? k.split('.')[1]} ${v}`);
    if (n.wait) lines.push(`wait ${n.wait}`);
    const bw = 92;
    const bh = lines.length * 15 + 10;
    g.append(svg('rect', { x: p.x - bw / 2, y: p.y - bh / 2, width: bw, height: bh, rx: 10, class: `g-node${i === 0 ? ' start' : ''}${onPath.has(i) ? ' on-path' : ''}` }));
    lines.forEach((t, j) => g.append(svg('text', { x: p.x, y: p.y - (lines.length - 1) * 7.5 + 3.5 + j * 15, 'text-anchor': 'middle', class: 'g-label', text: t })));
    root.append(g);
  });
  host.append(root);
  const legend = clear($('#graph-legend'));
  legend.append(el('span', { text: `${nodes.length} situations · ${edges.length} moves` }), el('span', { text: 'green ring: start' }), el('span', { text: 'red: shortest path to the ghost' }));
  if (ghost) legend.append(el('span', { text: ghost.title }));
});
