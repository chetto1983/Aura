const SEEN_KEY = 'aura.browser.control-notice';

/** Whether this device has shown the notice. A browser that refuses storage shows it again. */
export function controlNoticeSeen(): boolean {
  try {
    return localStorage.getItem(SEEN_KEY) !== null;
  } catch {
    return false;
  }
}

export function rememberControlNotice(): void {
  try {
    localStorage.setItem(SEEN_KEY, 'seen');
  } catch {
    // Refused: the notice comes back the next time.
  }
}
