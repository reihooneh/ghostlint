// Runs the Go checker off the main thread. Go's loader (wasm_exec.js) is a
// classic script, so this worker is a classic worker too.
/* global importScripts, Go */

const MAX_BYTES = 200 * 1024;
let ready = null;

function load() {
  if (!ready) {
    importScripts('../wasm_exec.js');
    const go = new Go();
    ready = fetch(new URL('../ghostlint.wasm', self.location.href))
      .then((r) => { if (!r.ok) throw new Error('checker download failed'); return r.arrayBuffer(); })
      .then((buf) => WebAssembly.instantiate(buf, go.importObject))
      .then(({ instance }) => {
        go.run(instance).then(() => { ready = null; }); // if Go ever exits, start afresh next time
        if (typeof self.ghostlintCheck !== 'function') throw new Error('checker did not start');
      });
  }
  return ready;
}

self.onmessage = async (ev) => {
  const msg = ev.data;
  if (!msg || typeof msg !== 'object' || typeof msg.id !== 'number') return;
  const reply = (body) => self.postMessage({ id: msg.id, ...body });
  try {
    if (msg.type !== 'check' || typeof msg.text !== 'string') return reply({ ok: false, errors: [{ line: 0, msg: 'Unknown request.' }] });
    if (new TextEncoder().encode(msg.text).length > MAX_BYTES) return reply({ ok: false, errors: [{ line: 0, msg: 'File is larger than 200 KB.' }] });
    await load();
    const t0 = performance.now();
    const out = JSON.parse(self.ghostlintCheck(msg.text));
    out.wallMs = Math.round(performance.now() - t0);
    reply(out);
  } catch (err) {
    ready = null;
    reply({ ok: false, errors: [{ line: 0, msg: String(err && err.message ? err.message : err) }] });
  }
};
