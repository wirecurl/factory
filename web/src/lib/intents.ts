// Intents any part of the interface may raise: the page that has the
// thing to do listens for them.

// newRun focuses a composer for a new run: the project's on its page,
// else the overview's. The page may already be open.
export function newRun(navigate: (to: string) => void, location: string) {
  if (!/^\/projects\/[^/]+$/.test(location)) navigate("/")
  requestAnimationFrame(() => window.dispatchEvent(new Event("factory:new-run")))
}

// openSearch opens the search of the toolbar from anywhere.
export function openSearch() {
  window.dispatchEvent(new Event("factory:search"))
}
