// Plays a finding's trace: a numbered timeline you can step through, the
// house acting out each step, and a table of what changed.
import { el, clear } from './dom.js';

export function createReplay({ timeline, table, slider, prev, next, play, caption, house }) {
  let trace = [];
  let at = 0;
  let timer = null;

  function renderTimeline() {
    clear(timeline);
    trace.forEach((step, i) => {
      const runs = el('ul', { class: 'tl-runs' });
      for (const r of step.runs ?? []) {
        for (const d of r.did) runs.append(el('li', {}, el('b', { text: r.automation }), ` ${d}`));
      }
      const btn = el('button', { type: 'button', class: 'tl-step', 'aria-current': i === at ? 'step' : false, 'data-i': i },
        el('span', { class: 'tl-n', text: String(i).padStart(2, '0') }),
        el('span', {}, el('span', { class: 'tl-event', text: i === 0 ? 'The house starts quiet' : capital(step.event) }), runs.childElementCount ? runs : null));
      btn.addEventListener('click', () => go(i));
      timeline.append(el('li', {}, btn));
    });
  }

  function renderTable() {
    clear(table);
    const step = trace[at];
    if (!step) return;
    const before = at > 0 ? trace[at - 1].state.values : step.state.values;
    const rows = Object.entries(step.state.values).sort(([a], [b]) => a.localeCompare(b));
    for (const [id, v] of rows) {
      table.append(el('tr', { class: before[id] !== v ? 'changed' : '' }, el('td', { text: id }), el('td', { text: v })));
    }
    if (step.state.clock) table.append(el('tr', {}, el('td', { text: 'time of day' }), el('td', { text: step.state.clock })));
    for (const t of step.state.timers ?? []) {
      table.append(el('tr', {}, el('td', { text: `${t.automation} (${t.kind === 'for' ? 'waiting for' : 'delay'})` }), el('td', { text: `${t.minutes} min left` })));
    }
  }

  function go(i) {
    at = Math.max(0, Math.min(trace.length - 1, i));
    slider.value = String(at);
    for (const b of timeline.querySelectorAll('.tl-step')) {
      if (Number(b.dataset.i) === at) b.setAttribute('aria-current', 'step');
      else b.removeAttribute('aria-current');
    }
    caption.textContent = trace.length ? `Step ${at} of ${trace.length - 1}` : '';
    house?.show(trace[at]?.state.values);
    renderTable();
  }

  function stop() {
    if (timer) clearInterval(timer);
    timer = null;
    play.textContent = 'Play';
  }

  function load(t) {
    stop();
    trace = t ?? [];
    slider.max = String(Math.max(0, trace.length - 1));
    renderTimeline();
    go(0);
  }

  slider.addEventListener('input', () => { stop(); go(Number(slider.value)); });
  prev.addEventListener('click', () => { stop(); go(at - 1); });
  next.addEventListener('click', () => { stop(); go(at + 1); });
  play.addEventListener('click', () => {
    if (timer) { stop(); return; }
    if (at >= trace.length - 1) go(0);
    play.textContent = 'Pause';
    timer = setInterval(() => {
      if (at >= trace.length - 1) { stop(); return; }
      go(at + 1);
    }, 1300);
  });

  return { load, go, stop };
}

const capital = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);
