// Compile the Go checker to WebAssembly and copy Go's matching JS loader.
import { spawnSync } from 'node:child_process';
import { copyFileSync, existsSync, mkdirSync, statSync } from 'node:fs';
import { join } from 'node:path';

mkdirSync('site/public', { recursive: true });
const env = { ...process.env, GOOS: 'js', GOARCH: 'wasm', CGO_ENABLED: '0' };
const r = spawnSync('go', ['build', '-trimpath', '-buildvcs=false', '-ldflags=-s -w', '-o', '../site/public/ghostlint.wasm', './cmd/wasm'],
  { cwd: 'core', env, stdio: 'inherit' });
if (r.status !== 0) process.exit(r.status ?? 1);

const root = spawnSync('go', ['env', 'GOROOT'], { encoding: 'utf8' }).stdout.trim();
// Go 1.24 moved the loader from misc/wasm to lib/wasm.
const loader = [join(root, 'lib/wasm/wasm_exec.js'), join(root, 'misc/wasm/wasm_exec.js')].find(existsSync);
if (!loader) {
  console.error('could not find wasm_exec.js in', root);
  process.exit(1);
}
copyFileSync(loader, 'site/public/wasm_exec.js');
console.log(`built site/public/ghostlint.wasm (${statSync('site/public/ghostlint.wasm').size} bytes)`);
