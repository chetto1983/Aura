const FOCUSABLE_SELECTOR =
  'button, [href], input, textarea, select, [tabindex]:not([tabindex="-1"])';

function isFocusable(node: HTMLElement): boolean {
  return !node.hasAttribute('disabled');
}

/** Focus went with an element that left the page, or was never anywhere. */
export function focusIsLost(): boolean {
  const active = document.activeElement;
  return active === null || active === document.body || !active.isConnected;
}

function focusables(root: HTMLElement): HTMLElement[] {
  return Array.from(root.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter(isFocusable);
}

export function focusFirstDescendant(root: HTMLElement | null | undefined): void {
  if (root) focusables(root).at(0)?.focus();
}

/**
 * Moves lost focus to root's first focusable element, waiting for one to mount if root has none
 * yet (lazy content). Focus that sits somewhere is left there. Returns the cancel.
 */
export function focusFirstWhenLost(root: HTMLElement): () => void {
  const settle = (): boolean => {
    if (!focusIsLost()) return true;
    const first = focusables(root).at(0);
    first?.focus();
    return first !== undefined;
  };
  if (settle()) return () => undefined;
  const observer = new MutationObserver(() => {
    if (settle()) observer.disconnect();
  });
  observer.observe(root, { childList: true, subtree: true });
  return () => {
    observer.disconnect();
  };
}

// Tab wraps inside root. From an element of root outside the tab order (a container focused by
// script, such as a view root with tabIndex -1) it goes to the edge it moves towards, instead of
// leaving to whatever precedes or follows root in the document. Focus outside root is not its
// business: it may sit in a dialog opened over root.
export function trapTabKey(event: KeyboardEvent, root: HTMLElement | null | undefined): void {
  if (event.key !== 'Tab' || !root) return;
  const active = document.activeElement;
  if (!(active instanceof HTMLElement) || !root.contains(active)) return;
  const nodes = focusables(root);
  const first = nodes.at(0);
  const last = nodes.at(-1);
  if (first === undefined || last === undefined) return;
  const inOrder = active.tabIndex >= 0;
  if (event.shiftKey && (active === first || !inOrder)) {
    event.preventDefault();
    last.focus();
  } else if (!event.shiftKey && (active === last || !inOrder)) {
    event.preventDefault();
    first.focus();
  }
}
