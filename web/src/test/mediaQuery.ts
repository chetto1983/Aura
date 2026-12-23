export function mediaQueryList(query: string, matches: boolean): MediaQueryList {
  return {
    matches,
    media: query,
    onchange: null,
    // oxlint-disable-next-line typescript/no-deprecated -- The browser interface requires legacy members in this test double.
    addListener: () => undefined,
    // oxlint-disable-next-line typescript/no-deprecated -- Keep the complete MediaQueryList contract for third-party consumers.
    removeListener: () => undefined,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    dispatchEvent: () => false,
  };
}

/** A matchMedia whose answer a test flips: every list it handed out reports the new answer and
 *  tells its `change` listeners, as a resized window does. */
export function switchableMatchMedia(initial: boolean, only?: string) {
  let matches = initial;
  const listeners = new Set<(event: Event) => void>();
  const matchMedia = (query: string): MediaQueryList => {
    const list = mediaQueryList(query, matches);
    // With `only`, every other query keeps answering no.
    const answers = only === undefined || query === only;
    Object.defineProperty(list, 'matches', { get: () => answers && matches });
    list.addEventListener = (_type: string, listener: (event: Event) => void) => {
      listeners.add(listener);
    };
    list.removeEventListener = (_type: string, listener: (event: Event) => void) => {
      listeners.delete(listener);
    };
    return list;
  };
  const set = (next: boolean) => {
    matches = next;
    for (const listener of [...listeners]) listener(new Event('change'));
  };
  return { matchMedia, set };
}
