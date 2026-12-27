// The notifications of /sw.js: vite.config.ts appends this file to the worker it writes. A push
// carries a Declarative Web Push message (internal/push/send.go).

/** Where a tap opens the cockpit: an address of this origin, home instead of anything else. A path
 * that starts with two slashes would be read as another site's address. */
function noticePath(navigate) {
  if (typeof navigate !== 'string') return '/';
  try {
    const url = new URL(navigate, self.location.origin);
    if (url.origin !== self.location.origin || url.pathname.startsWith('//')) return '/';
    return url.pathname + url.search + url.hash;
  } catch {
    return '/';
  }
}

/** A push that is not Aura's still shows something: a browser counts a silent one against the site. */
function noticeOf(data) {
  try {
    const { title, body, tag, navigate } = data.json().notification;
    if (typeof title === 'string' && title !== '') return { title, body, tag, navigate };
  } catch {
    // No text, or not the shape Aura sends.
  }
  return { title: 'Aura' };
}

/**
 * Whether taking the last notice's place should sound. The cards of one round arrive within seconds
 * and ring once; a later notice of the same conversation rings again. With none shown the browser
 * rings anyway, and of two that race the second replaces the first silently.
 */
async function ringsAgain(tag) {
  if (tag === '') return false;
  try {
    const [shown] = await self.registration.getNotifications({ tag });
    return shown !== undefined && Date.now() - shown.timestamp > 60_000;
  } catch {
    // The notice matters more than its sound.
    return false;
  }
}

async function show(title, options) {
  const renotify = await ringsAgain(options.tag);
  return self.registration.showNotification(title, { ...options, renotify });
}

// The routes main.tsx draws the cockpit on. A client's url is the one its page was loaded with, so a
// cockpit entered from /login does not match, and the tap opens another at the right place.
const COCKPIT = /^\/($|new$|c\/|(documents|mail)($|\/))/;

/** Brings the open cockpit forward and tells it where to go (usePushNotices), or opens one. */
async function openCockpit(path) {
  const windows = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
  // The mail surface and the previews are frames of the same origin.
  const pages = windows.filter(
    (client) => client.frameType === 'top-level' && COCKPIT.test(new URL(client.url).pathname),
  );
  const page = pages.find((client) => client.focused) ?? pages[0];
  if (page === undefined) return self.clients.openWindow(path);
  page.postMessage({ type: 'aura:open', path });
  return page.focus();
}

self.addEventListener('push', (event) => {
  // A browser that reads the declarative message shows it by itself, and hands it over here.
  if (event.notification) return;
  const { title, body = '', tag = '', navigate } = noticeOf(event.data);
  event.waitUntil(
    show(title, {
      body,
      tag,
      lang: 'it',
      icon: '/pwa-192.png',
      data: { path: noticePath(navigate) },
    }),
  );
});

self.addEventListener('notificationclick', (event) => {
  event.notification.close();
  event.waitUntil(openCockpit(event.notification.data.path));
});

// The browser ended a subscription and made no other. The cockpit saves the new one when it next
// starts (keepPushSaved).
self.addEventListener('pushsubscriptionchange', (event) => {
  const key = event.oldSubscription?.options.applicationServerKey;
  if (event.newSubscription || !key) return;
  event.waitUntil(
    self.registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key }),
  );
});
