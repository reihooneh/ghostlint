import { test, expect } from '@playwright/test';
import { findOverlaps, svgTextOutside, sidewaysScroll } from './layout.js';

const PAGES = [
  { path: '/index.html', ready: async (p) => expect(p.locator('#hero-step')).toContainText('step') },
  { path: '/check.html', ready: async (p) => expect(p.locator('.finding').first()).toBeVisible() },
  { path: '/ghosts.html', ready: async (p) => expect(p.locator('.guide-item h3')).toHaveCount(7, { timeout: 60_000 }) },
  { path: '/method.html', ready: async (p) => expect(p.locator('#graph svg')).toBeVisible() },
];

function watch(page) {
  const problems = [];
  page.on('console', (m) => { if (m.type() === 'error') problems.push(`console: ${m.text()}`); });
  page.on('pageerror', (e) => problems.push(`pageerror: ${e.message}`));
  page.route('**/*', (route) => {
    const url = new URL(route.request().url());
    if (url.hostname === '127.0.0.1' || url.protocol === 'data:' || url.protocol === 'blob:') return route.continue();
    problems.push(`external request: ${url.href}`);
    return route.abort();
  });
  return problems;
}

for (const pg of PAGES) {
  test(`${pg.path} is clean: no overlaps, no sideways scroll, no errors, strict CSP`, async ({ page }) => {
    const problems = watch(page);
    await page.goto(pg.path);
    await pg.ready(page);
    await page.waitForTimeout(400);
    const csp = await page.locator('meta[http-equiv="Content-Security-Policy"]').getAttribute('content');
    expect(csp).toContain("default-src 'none'");
    expect(csp).toContain("script-src 'self' 'wasm-unsafe-eval'");
    expect(csp).not.toContain('unsafe-inline');
    const html = await (await page.request.get(pg.path)).text();
    expect(html).not.toMatch(/<script(?![^>]*\bsrc=)[^>]*>/);
    expect(html).not.toMatch(/<style|\sstyle=|\son[a-z]+=/i);
    expect(await page.evaluate(sidewaysScroll)).toBeLessThanOrEqual(0);
    expect(await page.evaluate(findOverlaps)).toEqual([]);
    expect(await page.evaluate(svgTextOutside)).toEqual([]);
    expect(problems).toEqual([]);
  });
}

test('choosing a finding replays its trace step by step', async ({ page }) => {
  const problems = watch(page);
  await page.goto('/check.html');
  const findings = page.locator('.finding');
  await expect(findings.first()).toBeVisible();
  await findings.nth(2).click();
  await expect(findings.nth(2)).toHaveAttribute('aria-pressed', 'true');
  const steps = page.locator('.tl-step');
  expect(await steps.count()).toBeGreaterThan(1);
  await page.locator('#next').click();
  await expect(page.locator('#step-caption')).toContainText('Step 1');
  await expect(steps.nth(1)).toHaveAttribute('aria-current', 'step');
  expect(problems).toEqual([]);
});

test('the fixed house is reported clean', async ({ page }) => {
  await page.goto('/check.html');
  await expect(page.locator('.finding').first()).toBeVisible();
  await page.locator('#example').selectOption('fixed');
  await expect(page.locator('.clean')).toContainText('No ghosts found');
});

test('bad YAML shows errors as text with line links, and hostile text never becomes markup', async ({ page }) => {
  const problems = watch(page);
  await page.goto('/check.html');
  await expect(page.locator('.finding').first()).toBeVisible();
  await page.locator('#yaml').fill('- alias: "<img src=x onerror=alert(1)>"\n  trigger: {platform: state, entity_id: "<svg onload=alert(1)>"}\n  action: []\n');
  await page.locator('#run').click();
  await expect(page.locator('#errors')).toContainText('Line 2');
  expect(await page.locator('img[src="x"], svg[onload]').count()).toBe(0);
  await page.locator('#yaml').fill('a: &x [1]\nb: *x\n');
  await page.locator('#run').click();
  await expect(page.locator('#errors')).toContainText('anchors and aliases');
  await page.locator('#errors a').first().click();
  expect(await page.evaluate(() => document.activeElement.id)).toBe('yaml');
  await page.locator('#yaml').fill('x'.repeat(205 * 1024));
  await page.locator('#run').click();
  await expect(page.locator('#errors')).toContainText('200 KB');
  expect(problems).toEqual([]);
});
