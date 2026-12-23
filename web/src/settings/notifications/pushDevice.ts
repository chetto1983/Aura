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

/** The key a subscription was made with, in the server's URL-safe base64. */
function keyOf(subscription: PushSubscription): string {
  const key = new Uint8Array(subscription.options.applicationServerKey ?? new ArrayBuffer(0));
  return btoa(String.fromCharCode(...key))
    .replaceAll('+', '-')
    .replaceAll('/', '_')
    .replaceAll('=', '');
}

/** Gives the server this browser's subscription, making it when there is none. One made with
 * another key, from before the install changed its own, cannot be sent to and is made again. */
async function saveSubscription(worker: ServiceWorkerRegistration): Promise<void> {
  const key = await fetchPushKey();
  if (key === null) throw new Error('this server sends no notifications');
  await navigator.serviceWorker.ready;
  let subscription = await worker.pushManager.getSubscription();
  if (subscription !== null && keyOf(subscription) !== key) {
    await subscription.unsubscribe();
    subscription = null;
  }
  subscription ??= await worker.pushManager.subscribe({
    userVisibleOnly: true,
    applicationServerKey: key,
  });
  await savePushDevice(deviceId(), subscription);
}

/**
 * What the switch shows. A subscription counts as `on` only once the server took it again: the one
 * this browser holds may be saved for whoever signed in here before.
 */
export async function readPushSupport(): Promise<PushSupport> {
  if (!window.isSecureContext) return 'address';
  if (!('serviceWorker' in navigator)) return 'unsupported';
  const worker = await pushWorker();
  if (worker === null) return 'address';
  if (!('PushManager' in window) || !('Notification' in window)) {
    return isIOSBrowserTab() ? 'home-screen' : 'unsupported';
  }
  if (Notification.permission === 'denied') return 'blocked';
  if (Notification.permission !== 'granted') return 'ready';
  if ((await worker.pushManager.getSubscription()) === null) return 'ready';
  await saveSubscription(worker);
  return 'on';
}

let turningOn: Promise<PushSupport> | undefined;

/**
 * Asks for the permission first, because a browser takes the question only inside a press; then
 * subscribes and saves. A question closed without an answer is `ready` again. Two presses at once
 * are one: measured 2026-12-23, they made two subscriptions.
 */
export function turnOnPush(): Promise<PushSupport> {
  turningOn ??= subscribeHere().finally(() => {
    turningOn = undefined;
  });
  return turningOn;
}

async function subscribeHere(): Promise<PushSupport> {
  const answer = await Notification.requestPermission();
  if (answer !== 'granted') return answer === 'denied' ? 'blocked' : 'ready';
  const worker = await pushWorker();
  if (worker === null) return 'address';
  try {
    await saveSubscription(worker);
  } catch (error) {
    await (await worker.pushManager.getSubscription())?.unsubscribe();
    throw error;
  }
  return 'on';
}

/** The server forgets the device first: if it cannot, the device is still on and the switch says so. */
export async function turnOffPush(): Promise<void> {
  const id = localStorage.getItem(DEVICE_ID_KEY);
  if (id === null) return;
  await removePushDevice(id);
  const worker = await navigator.serviceWorker.getRegistration('/');
  await (await worker?.pushManager.getSubscription())?.unsubscribe();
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
