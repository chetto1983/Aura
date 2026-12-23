import { isIOSBrowserTab } from '../../lib/installedApp';
import { fetchPushKey, removePushDevice, savePushDevice } from './pushApi';

// pushDevice.ts is what this browser can do about notifications, and the subscription it holds
// (docs/superpowers/specs/2026-12-23-push-notifications-design.md). The worker that shows them is
// web/pwa/push-worker.js, a part of /sw.js.

/**
 * - `on`: the server has this browser's subscription for the person signed in.
 * - `ready`: it can be turned on.
 * - `blocked`: the person, or the system, refused the site's notifications.
 * - `address`: the browser runs no worker from this address, which has no valid certificate.
 * - `home-screen`: an iPhone or iPad gives push only to the app added to the home screen.
 */
export type PushSupport = 'ready' | 'on' | 'blocked' | 'address' | 'home-screen' | 'unsupported';

/** The id this browser's device is kept under, so that saving it again renews one row. */
const DEVICE_ID_KEY = 'aura.push.device';

function deviceId(): string {
  const kept = localStorage.getItem(DEVICE_ID_KEY);
  if (kept !== null) return kept;
  const made = crypto.randomUUID();
  localStorage.setItem(DEVICE_ID_KEY, made);
  return made;
}

/** Changed by every off, in whichever tab: an on that was still waiting then does nothing. */
const OFF_MARK_KEY = 'aura.push.off';

/**
 * Reading, turning on and turning off each ask both the server and the browser, so they run one at a
 * time, over every tab: an off pressed during a read would otherwise be undone by the save the read
 * still had to send.
 */
function oneAtATime<T>(change: () => Promise<T>): Promise<T> {
  return navigator.locks.request('aura.push', change);
}

/** The worker registerSW.js registers too; null where the browser refuses it for the address. */
async function pushWorker(): Promise<ServiceWorkerRegistration | null> {
  try {
    return await navigator.serviceWorker.register('/sw.js', { scope: '/' });
  } catch (error) {
    // Measured 2026-12-23 with a certificate the browser does not trust.
    if (error instanceof DOMException && error.name === 'SecurityError') return null;
    throw error;
  }
}

/**
 * Resolves once no newer worker is on its way. Until then the old one answers, and one from before
 * notifications shows none. Measured 2026-12-23: about 40 s after an update.
 */
async function newestWorker(worker: ServiceWorkerRegistration): Promise<void> {
  const newer = worker.installing ?? worker.waiting;
  if (newer === null) return;
  await new Promise<void>((resolve) => {
    const look = () => {
      if (newer.state !== 'activated' && newer.state !== 'redundant') return;
      newer.removeEventListener('statechange', look);
      resolve();
    };
    newer.addEventListener('statechange', look);
    look();
  });
  // A first install that failed leaves no worker at all, and `ready` would never answer.
  if (worker.active === null) throw new Error('no worker could be installed');
}

/** The key a subscription was made with, in the server's URL-safe base64. */
function keyOf(subscription: PushSubscription): string {
  const key = new Uint8Array(subscription.options.applicationServerKey ?? new ArrayBuffer(0));
  return btoa(String.fromCharCode(...key))
    .replaceAll('+', '-')
    .replaceAll('/', '_')
    .replaceAll('=', '');
}

/** Gives the server the subscription this browser holds, or a new one for null. One made with another
 * key, from before the install changed its own, cannot be sent to and is made again. */
async function saveSubscription(
  worker: ServiceWorkerRegistration,
  held: PushSubscription | null,
): Promise<void> {
  const key = await fetchPushKey();
  if (key === null) throw new Error('this server sends no notifications');
  let subscription = held;
  if (subscription !== null && keyOf(subscription) !== key) {
    await subscription.unsubscribe();
    subscription = null;
  }
  if (subscription === null) {
    await navigator.serviceWorker.ready;
    subscription = await worker.pushManager.subscribe({
      userVisibleOnly: true,
      applicationServerKey: key,
    });
  }
  await savePushDevice(deviceId(), subscription);
}

/**
 * What the switch shows. A subscription counts as `on` only once the server took it again: the one
 * this browser holds may be saved for whoever signed in here before. Without one it is off, and
 * reading never makes one.
 */
export async function readPushSupport(): Promise<PushSupport> {
  if (!window.isSecureContext) return 'address';
  if (!('serviceWorker' in navigator)) return 'unsupported';
  return oneAtATime(readHere);
}

async function readHere(): Promise<PushSupport> {
  const worker = await pushWorker();
  if (worker === null) return 'address';
  if (!('PushManager' in window) || !('Notification' in window)) {
    return isIOSBrowserTab() ? 'home-screen' : 'unsupported';
  }
  if (Notification.permission === 'denied') return 'blocked';
  if (Notification.permission !== 'granted') return 'ready';
  const held = await worker.pushManager.getSubscription();
  if (held === null) return 'ready';
  await saveSubscription(worker, held);
  return 'on';
}

let turningOn: Promise<PushSupport> | undefined;

/**
 * Asks for the permission first, because a browser takes the question only inside a press; then
 * subscribes and saves. A question closed without an answer is `ready` again. Two presses at once
 * are one: measured 2026-12-23, they made two subscriptions.
 */
export function turnOnPush(): Promise<PushSupport> {
  if (turningOn !== undefined) return turningOn;
  const mine = askAndSubscribe(localStorage.getItem(OFF_MARK_KEY)).finally(() => {
    if (turningOn === mine) turningOn = undefined;
  });
  turningOn = mine;
  return mine;
}

async function askAndSubscribe(offMark: string | null): Promise<PushSupport> {
  const answer = await Notification.requestPermission();
  if (answer !== 'granted') return answer === 'denied' ? 'blocked' : 'ready';
  const worker = await pushWorker();
  if (worker === null) return 'address';
  // Outside the lock: neither an off nor a read waits for an install.
  await newestWorker(worker);
  return oneAtATime(async () =>
    localStorage.getItem(OFF_MARK_KEY) === offMark ? subscribeHere(worker) : 'ready',
  );
}

async function subscribeHere(worker: ServiceWorkerRegistration): Promise<PushSupport> {
  try {
    await saveSubscription(worker, await worker.pushManager.getSubscription());
  } catch (error) {
    await (await worker.pushManager.getSubscription())?.unsubscribe();
    throw error;
  }
  return 'on';
}

/** The server forgets the device first: if it cannot, the device is still on and the switch says so. */
export async function turnOffPush(): Promise<void> {
  if (!('serviceWorker' in navigator)) return;
  localStorage.setItem(OFF_MARK_KEY, crypto.randomUUID());
  turningOn = undefined;
  await oneAtATime(async () => {
    const id = localStorage.getItem(DEVICE_ID_KEY);
    if (id === null) return;
    await removePushDevice(id);
    const worker = await navigator.serviceWorker.getRegistration('/');
    await (await worker?.pushManager.getSubscription())?.unsubscribe();
  });
}

/** Saves this browser's subscription for the person signed in, at each start of the cockpit. A
 * failure is silent: the switch tells it to whoever looks, and the next start tries again. */
export async function keepPushSaved(): Promise<void> {
  try {
    await readPushSupport();
  } catch {
    // Nothing on this page waits for it.
  }
}
