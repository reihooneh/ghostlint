import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { buildSync } from 'esbuild';

// Load Go's loader and the checker exactly as the worker does.
await import(new URL('../../site/public/wasm_exec.js', import.meta.url));
const go = new globalThis.Go();
const { instance } = await WebAssembly.instantiate(readFileSync(new URL('../../site/public/ghostlint.wasm', import.meta.url)), go.importObject);
go.run(instance);
const check = (text) => JSON.parse(globalThis.ghostlintCheck(text));

// The field guide imports .yaml files; bundle it in memory to read it here.
const bundled = buildSync({ entryPoints: ['site/src/data/ghosts.js'], bundle: true, write: false, format: 'esm', loader: { '.yaml': 'text' } });
const { GHOSTS, EXAMPLES } = await import(`data:text/javascript;base64,${Buffer.from(bundled.outputFiles[0].text).toString('base64')}`);

test('every field-guide ghost is found by the real checker', () => {
  for (const g of GHOSTS) {
    const r = check(g.yaml);
    assert.equal(r.ok, true, `${g.id}: ${JSON.stringify(r.errors)}`);
    assert.ok(r.report.findings.some((f) => f.kind === g.id), `${g.id} not found`);
  }
});

test('the fixed house is clean and the haunted one is not', () => {
  const fixed = check(EXAMPLES.find((x) => x.id === 'fixed').yaml);
  assert.equal(fixed.report.findings.length, 0, JSON.stringify(fixed.report.findings.map((f) => f.title)));
  const haunted = check(EXAMPLES.find((x) => x.id === 'haunted').yaml);
  assert.ok(haunted.report.findings.length >= 5);
  for (const f of haunted.report.findings) {
    for (const s of f.trace ?? []) assert.equal(typeof s.event, 'string');
  }
});

test('the motion light comes with a small drawable graph and a highlighted path', () => {
  const r = check(EXAMPLES.find((x) => x.id === 'motion').yaml);
  assert.ok(r.report.graph.nodes.length > 2 && r.report.graph.nodes.length <= 60);
  const f = r.report.findings.find((x) => x.path);
  assert.ok(f && f.path[0] === 0);
  for (const id of f.path) assert.ok(id < r.report.graph.nodes.length);
});

test('hostile input is refused with a reason, never a crash', () => {
  const bomb = 'a: &a [x, x]\nb: &b [*a, *a]\nc: [*b, *b]\n';
  const cases = [
    bomb,
    '!!python/object:builtins.print ["hello"]',
    'a: !include secrets.yaml',
    '\u0000',
    'x'.repeat(210 * 1024),
    '['.repeat(5000),
    '- alias: <script>alert(1)</script>\n  trigger: {platform: state, entity_id: light.a}\n  action: []\n',
    '- trigger: {platform: template, value_template: "{{ states.x }}"}\n  action: []',
  ];
  for (const c of cases) {
    const r = check(c);
    if (r.ok) {
      // the <script> alias is valid YAML: it must come back as plain data
      assert.ok(r.automations.every((a) => typeof a.alias === 'string'));
      continue;
    }
    assert.ok(r.errors.length >= 1 && r.errors.every((e) => typeof e.msg === 'string' && e.msg.length < 400), c.slice(0, 40));
    assert.ok(!r.errors.some((e) => /internal error/.test(e.msg)), c.slice(0, 40));
  }
});

test('non-string calls are refused', () => {
  assert.equal(JSON.parse(globalThis.ghostlintCheck(42)).ok, false);
  assert.equal(JSON.parse(globalThis.ghostlintCheck()).ok, false);
});
