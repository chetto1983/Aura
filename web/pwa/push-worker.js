// The notifications of /sw.js: vite.config.ts appends this file to the worker it writes. A push
// carries a Declarative Web Push message (internal/push/send.go).

/** Where a tap opens the cockpit: an address of this origin, home instead of anything else. */
function noticePath(navigate) {
  if (typeof navigate !== 'string') return '/';
  try {
    const url = new URL(navigate, self.location.origin);
    return url.origin === self.location.origin ? url.pathname + url.search + url.hash : '/';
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

/** Brings the open cockpit forward and tells it where to go (usePushNotices), or opens one. */
async function openCockpit(path) {
  const windows = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
  // The mail surface and the previews are frames of the same origin.
  const pages = windows.filter((client) => client.frameType === 'top-level');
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
    self.registration.showNotification(title, {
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
