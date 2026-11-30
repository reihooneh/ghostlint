// Build the static site into dist/: bundle each page's script and the
// checker worker, bundle the stylesheet with its self-hosted fonts, stitch the
// shared header and footer into every page, and copy the wasm checker.
import { build } from 'esbuild';
import { cpSync, existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';

const out = 'dist';
if (!existsSync('site/public/ghostlint.wasm')) {
  console.error('site/public/ghostlint.wasm is missing: run `npm run build:wasm` first');
  process.exit(1);
}
rmSync(out, { recursive: true, force: true });
mkdirSync(`${out}/assets`, { recursive: true });

const pages = ['home', 'check', 'ghosts', 'method'];
await build({
  entryPoints: pages.map((p) => `site/src/pages/${p}.js`),
  outdir: `${out}/assets/js`, bundle: true, format: 'esm', minify: true, target: 'es2020', loader: { '.yaml': 'text' },
  legalComments: 'none', logLevel: 'warning',
});
await build({
  entryPoints: ['site/src/engine/worker.js'],
  outfile: `${out}/assets/js/worker.js`, bundle: true, format: 'iife', minify: true, target: 'es2020', logLevel: 'warning',
});
await build({
  entryPoints: ['site/src/css/site.css'],
  outfile: `${out}/assets/css/site.css`, bundle: true, minify: true,
  loader: { '.woff2': 'file', '.woff': 'file' }, assetNames: '../fonts/[name]-[hash]', logLevel: 'warning',
});

const part = (n) => readFileSync(`site/partials/${n}.html`, 'utf8').trim();
for (const file of readdirSync('site/pages').filter((f) => f.endsWith('.html'))) {
  const html = readFileSync(`site/pages/${file}`, 'utf8')
    .replace('<!--#head-->', part('head'))
    .replace('<!--#header-->', part('header'))
    .replace('<!--#footer-->', part('footer'));
  if (/<!--#/.test(html)) throw new Error(`unresolved include in ${file}`);
  writeFileSync(`${out}/${file}`, html);
}
cpSync('site/public', `${out}/assets`, { recursive: true });
writeFileSync(`${out}/.nojekyll`, '');
console.log('built dist/');
