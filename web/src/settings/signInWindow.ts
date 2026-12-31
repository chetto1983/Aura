const NAME = 'aura-chatgpt-login';

/**
 * Opens the ChatGPT sign-in's window, blank, with words in it at once: the page that will fill it
 * takes a moment. It must be called straight from the press, or the browser blocks it. The words
 * go in through the DOM, not as markup, in the colours and the text size the page has now.
 */
export function openSignInWindow(words: string): Window | null {
  let popup = openBlank();
  // One left over from before this page was reloaded is found by its name, and would lose the words
  // when it goes blank. It is not closed at the reload: the person may be signing in there.
  if (popup !== null && popup.document.body.childElementCount > 0) {
    popup.close();
    popup = openBlank();
  }
  if (popup === null) return null;
  popup.opener = null;
  write(popup, words);
  // Firefox puts a second blank document in place of the first, words and all (146, 2026-12-31).
  // The guard is for the page that follows, which can come up in the same Window object.
  const opened = popup;
  opened.addEventListener('load', () => {
    if (opened.location.href === 'about:blank') write(opened, words);
  });
  return opened;
}

/**
 * Brings the open window to the front, by its name: Chromium lets focus() raise a window only for
 * its opener, which this one does not have. With no window of that name it would open an empty one.
 */
export function raiseSignInWindow() {
  const popup = window.open('', NAME);
  if (popup !== null) popup.opener = null;
}

function openBlank(): Window | null {
  return window.open('about:blank', NAME, 'popup,width=1000,height=800');
}

function write(popup: Window, words: string) {
  const page = popup.document;
  const root = getComputedStyle(document.documentElement);
  const body = getComputedStyle(document.body);
  page.title = words;
  page.documentElement.lang = document.documentElement.lang;
  page.documentElement.style.colorScheme = root.colorScheme;
  page.documentElement.style.fontSize = root.fontSize;
  // Without it a phone lays a blank page out at desktop width, and the words come out tiny.
  const viewport = page.createElement('meta');
  viewport.name = 'viewport';
  viewport.content = 'width=device-width, initial-scale=1';
  page.head.append(viewport);
  const line = page.createElement('p');
  line.setAttribute('role', 'status');
  line.textContent = words;
  Object.assign(page.body.style, {
    alignItems: 'center',
    backgroundColor: body.backgroundColor,
    color: body.color,
    display: 'flex',
    fontFamily: body.fontFamily,
    fontSize: '1.125rem',
    justifyContent: 'center',
    margin: '0',
    minHeight: '100vh',
  });
  page.body.replaceChildren(line);
}
