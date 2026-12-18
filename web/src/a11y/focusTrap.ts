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

// Tab wraps inside root whenever no control of root lies ahead: from the last one, from an element
// outside the tab order after it (a heading focused by script), or from a container that holds
// the first (a view root with tabIndex -1), Tab goes to the first; Shift+Tab mirrors it. From an
// element outside the tab order between the edges the browser moves on as usual. Focus outside
// root is not its business: it may sit in a dialog opened over root.
export function trapTabKey(event: KeyboardEvent, root: HTMLElement | null | undefined): void {
  if (event.key !== 'Tab' || !root) return;
  const active = document.activeElement;
  if (!(active instanceof HTMLElement) || !root.contains(active)) return;
  const nodes = focusables(root);
  const first = nodes.at(0);
  const last = nodes.at(-1);
  if (first === undefined || last === undefined) return;
  const holds = (edge: HTMLElement) => active.tabIndex < 0 && active.contains(edge);
  const beyond = (edge: HTMLElement, side: number) =>
    active === edge || (edge.compareDocumentPosition(active) & side) !== 0;
  if (event.shiftKey && (beyond(first, Node.DOCUMENT_POSITION_PRECEDING) || holds(last))) {
    event.preventDefault();
    last.focus();
  } else if (!event.shiftKey && (beyond(last, Node.DOCUMENT_POSITION_FOLLOWING) || holds(first))) {
    event.preventDefault();
    first.focus();
  }
}
