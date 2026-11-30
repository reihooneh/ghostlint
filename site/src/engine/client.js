// Promise wrapper around the checker worker.
let worker = null;
let nextId = 1;
const pending = new Map();

function get() {
  if (!worker) {
    worker = new Worker(new URL('./worker.js', import.meta.url));
    worker.onmessage = (ev) => {
      const { id, ...rest } = ev.data ?? {};
      const p = pending.get(id);
      if (p) { pending.delete(id); p(rest); }
    };
    worker.onerror = () => {
      for (const p of pending.values()) p({ ok: false, errors: [{ line: 0, msg: 'The checker stopped unexpectedly.' }] });
      pending.clear();
      worker = null;
    };
  }
  return worker;
}

export function check(text) {
  return new Promise((resolve) => {
    const id = nextId++;
    pending.set(id, resolve);
    get().postMessage({ id, type: 'check', text });
  });
}
