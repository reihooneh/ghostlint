// Checks run inside the page. Kept as plain functions so they can be passed
// to page.evaluate().

/** Pairs of visible text, labels or controls whose boxes overlap. */
export function findOverlaps() {
  // Measure from the top, so the sticky header sits where the layout put it.
  window.scrollTo(0, 0);
  const visible = (el) => {
    const r = el.getBoundingClientRect();
    if (r.width < 1 || r.height < 1 || r.right <= 0 || r.bottom <= 0) return false;
    const st = getComputedStyle(el);
    if (st.visibility === 'hidden' || st.display === 'none' || Number(st.opacity) === 0) return false;
    if (el.closest('details:not([open]) > :not(summary)')) return false;
    return true;
  };
  // Clip a box by every scrolling or clipping ancestor, so rows scrolled out
  // of a table's view do not count as sitting on top of what follows.
  const clip = (el, r) => {
    let box = { left: r.left, top: r.top, right: r.right, bottom: r.bottom };
    for (let a = el.parentElement; a && a !== document.body; a = a.parentElement) {
      const st = getComputedStyle(a);
      if (st.overflowX === 'visible' && st.overflowY === 'visible') continue;
      const c = a.getBoundingClientRect();
      box = { left: Math.max(box.left, c.left), top: Math.max(box.top, c.top), right: Math.min(box.right, c.right), bottom: Math.min(box.bottom, c.bottom) };
    }
    return box.right - box.left >= 1 && box.bottom - box.top >= 1 ? box : null;
  };
  const items = [];
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    if (!n.textContent.trim()) continue;
    const host = n.parentElement;
    if (!host || host.closest('script,style,title,option') || !visible(host)) continue;
    const range = document.createRange();
    range.selectNodeContents(n);
    for (const r of range.getClientRects()) {
      const c = clip(host, r);
      if (c) items.push({ el: host, r: c, what: `"${n.textContent.trim().slice(0, 30)}"` });
    }
  }
  for (const el of document.querySelectorAll('button, input, select, textarea, a.btn, canvas')) {
    const c = visible(el) && clip(el, el.getBoundingClientRect());
    if (c) items.push({ el, r: c, what: `<${el.tagName.toLowerCase()} ${el.id || el.textContent.trim().slice(0, 20)}>` });
  }
  const out = [];
  for (let i = 0; i < items.length; i++) {
    for (let j = i + 1; j < items.length; j++) {
      const a = items[i];
      const b = items[j];
      if (a.el === b.el || a.el.contains(b.el) || b.el.contains(a.el)) continue;
      const w = Math.min(a.r.right, b.r.right) - Math.max(a.r.left, b.r.left);
      const h = Math.min(a.r.bottom, b.r.bottom) - Math.max(a.r.top, b.r.top);
      if (w > 2 && h > 2) out.push(`${a.what} × ${b.what}`);
    }
  }
  return out;
}

/** SVG text that pokes outside its own drawing. */
export function svgTextOutside() {
  const out = [];
  for (const t of document.querySelectorAll('svg text')) {
    const svgEl = t.closest('svg');
    const s = svgEl.getBoundingClientRect();
    const r = t.getBoundingClientRect();
    if (r.width === 0) continue;
    if (r.left < s.left - 1 || r.right > s.right + 1 || r.top < s.top - 1 || r.bottom > s.bottom + 1) out.push(t.textContent);
  }
  return out;
}

export function sidewaysScroll() {
  return document.documentElement.scrollWidth - window.innerWidth;
}
