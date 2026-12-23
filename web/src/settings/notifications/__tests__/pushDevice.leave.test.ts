import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  closePushBrowser,
  openPushBrowser,
  otherWorker,
  PUSH_KEY_BYTES,
  removedPush,
  savedPush,
  servePush,
} from '../../../test/pushBrowser';
import { keepPushSaved, leavePush, readPushSupport, turnOffPush, turnOnPush } from '../pushDevice';

// What a sign-out leaves on this browser, and how long it may take about it.

const onBrowser = () => openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });

/** Resolves once leavePush did, however long the server or another tab takes. */
function leaving() {
  const state = { left: false };
  void leavePush().then(() => {
    state.left = true;
  });
  return state;
}

beforeEach(() => {
  localStorage.clear();
});

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  closePushBrowser();
});

describe('leavePush', () => {
  it('has the server forget the device and drops the subscription', async () => {
    const writes = servePush();
    const browser = onBrowser();
    await keepPushSaved();
    await leavePush();
    expect(writes).toEqual([savedPush(1), removedPush()]);
    expect(browser.held()).toBeNull();
    expect(localStorage.getItem('aura.push.off')).not.toBeNull();
    // A sign-out is not a "Not now": whoever signs in next may be offered again.
    expect(localStorage.getItem('aura.push.offer.later')).toBeNull();
  });

  it('drops the subscription when the server refuses the removal', async () => {
    servePush({ delete: 500 });
    const browser = onBrowser();
    await keepPushSaved();
    await leavePush();
    expect(browser.held()).toBeNull();
  });

  it('drops the subscription offline', async () => {
    const browser = onBrowser();
    localStorage.setItem('aura.push.device', 'd-1');
    vi.stubGlobal('fetch', () => Promise.reject(new TypeError('offline')));
    await leavePush();
    expect(browser.held()).toBeNull();
  });

  it('drops a subscription whose device id this browser lost', async () => {
    const writes = servePush();
    const browser = onBrowser();
    await leavePush();
    expect(writes).toEqual([]);
    expect(browser.held()).toBeNull();
  });

  it('gives up on a server that does not answer', async () => {
    vi.useFakeTimers();
    servePush({ delay: 60_000 });
    const browser = onBrowser();
    localStorage.setItem('aura.push.device', 'd-1');
    const sign = leaving();
    await vi.advanceTimersByTimeAsync(2000);
    expect(sign.left).toBe(false);
    await vi.advanceTimersByTimeAsync(1500);
    expect(sign.left).toBe(true);
    expect(browser.held()).toBeNull();
  });

  it('gives up on a lock another tab holds, and removes nothing later', async () => {
    vi.useFakeTimers();
    const writes = servePush();
    const browser = onBrowser();
    localStorage.setItem('aura.push.device', 'd-1');
    let release = (): void => undefined;
    void navigator.locks.request(
      'aura.push',
      {},
      () =>
        new Promise<void>((resolve) => {
          release = resolve;
        }),
    );
    const sign = leaving();
    await vi.advanceTimersByTimeAsync(3500);
    expect(sign.left).toBe(true);
    expect(browser.held()).toBeNull();
    release();
    await vi.advanceTimersByTimeAsync(10_000);
    expect(writes).toEqual([]);
  });

  it('does not wait for a browser that never drops its subscription', async () => {
    vi.useFakeTimers();
    servePush();
    onBrowser();
    await keepPushSaved();
    const worker = await navigator.serviceWorker.getRegistration('/');
    const held = await worker?.pushManager.getSubscription();
    if (held == null) throw new Error('no subscription');
    held.unsubscribe = () => new Promise<boolean>(() => undefined);
    const sign = leaving();
    await vi.advanceTimersByTimeAsync(3500);
    expect(sign.left).toBe(true);
    // The lock is free again for whoever signs in next.
    expect(await readPushSupport()).toBe('on');
  });

  it('turns nothing on that was still waiting for the worker', async () => {
    const writes = servePush();
    const browser = openPushBrowser({ permission: 'granted', pending: 'installing' });
    const turning = turnOnPush();
    await leavePush();
    browser.step('activated');
    expect(await turning).toBe('ready');
    expect(browser.subscribe).not.toHaveBeenCalled();
    expect(writes).toEqual([]);
  });

  it('does nothing in a browser with no worker', async () => {
    openPushBrowser();
    Reflect.deleteProperty(navigator, 'serviceWorker');
    await expect(leavePush()).resolves.toBeUndefined();
  });

  it('drops the subscription with a storage that refuses', async () => {
    const browser = onBrowser();
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new DOMException('quota', 'QuotaExceededError');
    });
    await expect(leavePush()).resolves.toBeUndefined();
    expect(browser.held()).toBeNull();
  });
});

// The permission is the address's, not one worker's: another scope subscribed under it would go on
// showing its notices on a phone nobody is signed in on.
describe('leavePush, on every worker of this address', () => {
  const withOthers = (...others: ReturnType<typeof otherWorker>[]) =>
    openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES, others });

  it('drops the subscription of each, after the server forgot this device', async () => {
    const writes = servePush();
    const other = otherWorker();
    const browser = withOthers(other);
    await keepPushSaved();
    await leavePush();
    expect(browser.held()).toBeNull();
    expect(other.subscribed()).toBe(false);
    expect(writes).toEqual([savedPush(1), removedPush()]);
  });

  it('drops them when the server cannot be told', async () => {
    servePush({ delete: 500 });
    const other = otherWorker();
    withOthers(other);
    await keepPushSaved();
    await leavePush();
    expect(other.subscribed()).toBe(false);
  });

  it('is not held up, nor are the others, by one that never ends', async () => {
    vi.useFakeTimers();
    servePush();
    const other = otherWorker();
    const browser = withOthers(
      otherWorker(() => new Promise<boolean>(() => undefined)),
      other,
    );
    const sign = leaving();
    await vi.advanceTimersByTimeAsync(3500);
    expect(sign.left).toBe(true);
    expect(browser.held()).toBeNull();
    expect(other.subscribed()).toBe(false);
  });

  it('drops the others when one refuses', async () => {
    servePush();
    const other = otherWorker();
    withOthers(
      otherWorker(() => Promise.reject(new DOMException('no', 'AbortError'))),
      other,
    );
    await expect(leavePush()).resolves.toBeUndefined();
    expect(other.subscribed()).toBe(false);
  });

  it('never fails where the browser will not list its workers', async () => {
    servePush();
    withOthers();
    Object.defineProperty(navigator.serviceWorker, 'getRegistrations', {
      value: () => Promise.reject(new DOMException('no', 'SecurityError')),
    });
    await expect(leavePush()).resolves.toBeUndefined();
  });

  it('leaves them alone at the switch, which is this cockpit only', async () => {
    servePush();
    const other = otherWorker();
    withOthers(other);
    await keepPushSaved();
    await turnOffPush();
    expect(other.subscribed()).toBe(true);
  });
});
