// Highlight the current page in the main navigation.
export function markNav() {
  const page = document.body.dataset.page;
  for (const a of document.querySelectorAll('.nav a')) {
    if (a.dataset.page === page) a.setAttribute('aria-current', 'page');
  }
}
