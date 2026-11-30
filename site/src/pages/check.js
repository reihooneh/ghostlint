import { EXAMPLES, GHOSTS } from '../data/ghosts.js';
import { check } from '../engine/client.js';
import { createHouse } from '../ui/house3d.js';
import { createReplay } from '../ui/replay.js';
import { $, el, clear } from '../ui/dom.js';
import { markNav } from '../ui/nav.js';

markNav();

const editor = $('#yaml');
const select = $('#example');
for (const x of EXAMPLES) select.append(el('option', { value: x.id, text: x.name }));
for (const g of GHOSTS) select.append(el('option', { value: `ghost:${g.id}`, text: `Field guide: ${g.name}` }));

const house = createHouse($('#house'), { label: 'A doll’s house acting out the selected trace' });
const replay = createReplay({
  timeline: $('#timeline'), table: $('#state'), slider: $('#slider'), prev: $('#prev'), next: $('#next'),
  play: $('#play'), caption: $('#step-caption'), house,
});

function source(id) {
  if (id.startsWith('ghost:')) return GHOSTS.find((g) => `ghost:${g.id}` === id)?.yaml ?? '';
  return EXAMPLES.find((x) => x.id === id)?.yaml ?? '';
}

function showErrors(list) {
  const box = clear($('#errors'));
  if (!list?.length) return;
  const ul = el('ul');
  for (const e of list) {
    const text = e.line ? `Line ${e.line}: ${e.msg}` : e.msg;
    const li = el('li', {}, e.line ? el('a', { href: '#yaml', text }) : text);
    li.firstChild?.addEventListener?.('click', (ev) => { ev.preventDefault(); goToLine(e.line); });
    ul.append(li);
  }
  box.append(ul);
}

function goToLine(n) {
  const lines = editor.value.split('\n');
  const start = lines.slice(0, n - 1).reduce((a, l) => a + l.length + 1, 0);
  editor.focus();
  editor.setSelectionRange(start, start + (lines[n - 1]?.length ?? 0));
}

function stat(v, label) { return el('div', { class: 'stat' }, el('b', { text: v }), el('span', { text: label })); }

let current = [];
function select_(i) {
  for (const b of document.querySelectorAll('.finding')) b.setAttribute('aria-pressed', String(Number(b.dataset.i) === i));
  const f = current[i];
  replay.load(f?.trace?.length ? f.trace : []);
}

async function run() {
  const btn = $('#run');
  btn.disabled = true;
  $('#status').textContent = 'Exploring every situation…';
  const res = await check(editor.value);
  btn.disabled = false;
  clear($('#findings'));
  clear($('#summary'));
  clear($('#coverage'));
  if (!res.ok) {
    showErrors(res.errors);
    $('#status').textContent = 'Fix the file and try again.';
    replay.load([]);
    return;
  }
  showErrors([]);
  const st = res.report.stats;
  $('#status').textContent = `Explored ${st.states.toLocaleString('en-AU')} situations in ${res.wallMs ?? res.ms} ms${st.truncated ? ' (state budget reached)' : ''}`;
  house.setEntities(res.entities);
  $('#summary').append(stat(res.report.findings.length, 'ghosts found'), stat(st.states.toLocaleString('en-AU'), 'situations'), stat(st.depth, 'longest story'));
  current = res.report.findings;
  if (!current.length) {
    $('#findings').append(el('li', { class: 'clean' }, el('b', { text: 'No ghosts found.' }), 'Every reachable situation was checked.'));
  }
  current.forEach((f, i) => {
    const b = el('button', { type: 'button', class: 'finding', 'aria-pressed': 'false', 'data-i': i },
      el('span', { class: `sev sev-${f.severity}`, text: f.severity }),
      el('span', { class: 'finding-title', text: f.title }),
      el('span', { class: 'finding-detail', text: f.line ? `${f.detail} (line ${f.line})` : f.detail }));
    b.addEventListener('click', () => select_(i));
    $('#findings').append(el('li', {}, b));
  });
  for (const c of res.report.coverage) {
    $('#coverage').append(el('li', {}, el('span', { text: c.automation }), el('span', { class: 'mono', text: c.ran ? 'ran' : c.fired ? 'blocked' : 'never' })));
  }
  const firstWithTrace = current.findIndex((f) => f.trace?.length);
  if (firstWithTrace >= 0) select_(firstWithTrace);
  else replay.load(res.report.findings.length ? [] : [{ event: 'start', state: { values: Object.fromEntries(res.entities.map((e) => [e.id, e.values[0]])) } }]);
}

select.addEventListener('change', () => { editor.value = source(select.value); run(); });
$('#run').addEventListener('click', run);
editor.value = source('haunted');
run();
