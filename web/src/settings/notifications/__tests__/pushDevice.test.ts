import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  closePushBrowser,
  openPushBrowser,
  PUSH_KEY,
  PUSH_KEY_BYTES,
  removedPush,
  renewedPush,
  savedPush,
  servePush,
  setNavigator,
} from '../../../test/pushBrowser';
import { offerWasRefused } from '../pushMemory';
import { keepPushSaved, readPushSupport, turnOffPush, turnOnPush } from '../pushDevice';

beforeEach(() => {
  localStorage.clear();
});

afterEach(() => {
  vi.useRealTimers();
  closePushBrowser();
});

describe('readPushSupport', () => {
  it('is address where the browser refuses the worker, or the page is not secure', async () => {
    servePush();
    openPushBrowser({
      register: () => Promise.reject(new DOMException('SSL certificate error', 'SecurityError')),
    });
    expect(await readPushSupport()).toBe('address');
    openPushBrowser();
    vi.stubGlobal('isSecureContext', false);
    expect(await readPushSupport()).toBe('address');
  });

  it('does not take another failure of the worker for the address', async () => {
    openPushBrowser({ register: () => Promise.reject(new TypeError('offline')) });
    await expect(readPushSupport()).rejects.toThrow('offline');
  });

  it('is home-screen in a tab of an iPhone, and unsupported without push elsewhere', async () => {
    openPushBrowser();
    Reflect.deleteProperty(window, 'PushManager');
    expect(await readPushSupport()).toBe('unsupported');
    setNavigator('standalone', false);
    expect(await readPushSupport()).toBe('home-screen');
    setNavigator('standalone', true);
    expect(await readPushSupport()).toBe('unsupported');
  });

  it('is unsupported in a browser with no workers', async () => {
    openPushBrowser();
    Reflect.deleteProperty(navigator, 'serviceWorker');
    expect(await readPushSupport()).toBe('unsupported');
  });

  it('is blocked when refused, and ready without a subscription', async () => {
    const writes = servePush();
    openPushBrowser({ permission: 'denied' });
    expect(await readPushSupport()).toBe('blocked');
    openPushBrowser();
    expect(await readPushSupport()).toBe('ready');
    openPushBrowser({ permission: 'granted' });
    expect(await readPushSupport()).toBe('ready');
    expect(writes).toEqual([]);
  });

  it('is on only once the server has the subscription for who is signed in', async () => {
    const writes = servePush();
    openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
    expect(await readPushSupport()).toBe('on');
    expect(writes).toEqual([renewedPush(1)]);
    servePush({ put: 500 });
    await expect(readPushSupport()).rejects.toThrow('500');
  });

  it.each([
    ['', PUSH_KEY_BYTES],
    [' though the install changed its key', new ArrayBuffer(65)],
  ])('is off once the device was removed from another one%s', async (_, subscribed) => {
    const writes = servePush({ put: 409, refusal: 'push_device_removed' });
    const browser = openPushBrowser({ permission: 'granted', subscribed });
    expect(await readPushSupport()).toBe('ready');
    expect(browser.held()).toBeNull();
    expect(writes).toHaveLength(1);
    // The chat does not offer by itself what the person took off.
    expect(offerWasRefused()).toBe(true);
    // The next start has nothing to renew; the switch still turns it on.
    await keepPushSaved();
    expect(writes).toHaveLength(1);
    const accepted = servePush();
    expect(await turnOnPush()).toBe('on');
    expect(accepted[0]?.[0]).not.toContain('renew');
  });

  it('keeps the subscription when the save was refused for another reason', async () => {
    servePush({ put: 409, refusal: 'something_else' });
    const browser = openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
    await expect(readPushSupport()).rejects.toThrow('409');
    expect(browser.held()).not.toBeNull();
    expect(offerWasRefused()).toBe(false);
  });
});

describe('turnOnPush', () => {
  it('subscribes with the server key and saves the device', async () => {
    const writes = servePush();
    const { subscribe } = openPushBrowser();
    expect(await turnOnPush()).toBe('on');
    expect(subscribe).toHaveBeenCalledExactlyOnceWith({
      userVisibleOnly: true,
      applicationServerKey: PUSH_KEY,
    });
    expect(writes).toEqual([savedPush(1)]);
  });

  it('asks before anything else, inside the press', () => {
    const fetches = servePush();
    const { notification } = openPushBrowser({ answer: 'default' });
    void turnOnPush();
    expect(notification.requestPermission).toHaveBeenCalledOnce();
    expect(fetches).toEqual([]);
  });

  it('makes one device of two presses at once, and can be pressed again later', async () => {
    const writes = servePush();
    const { notification } = openPushBrowser();
    expect(await Promise.all([turnOnPush(), turnOnPush()])).toEqual(['on', 'on']);
    expect(notification.requestPermission).toHaveBeenCalledOnce();
    expect(writes).toHaveLength(1);
    await turnOnPush();
    expect(writes).toHaveLength(2);
    expect(writes[1]).toEqual(writes[0]);
  });

  it('is ready again when the question is closed, blocked when it is refused', async () => {
    const writes = servePush();
    openPushBrowser({ answer: 'default' });
    expect(await turnOnPush()).toBe('ready');
    openPushBrowser({ answer: 'denied' });
    expect(await turnOnPush()).toBe('blocked');
    expect(writes).toEqual([]);
  });

  it('is address where the browser refuses the worker', async () => {
    openPushBrowser({ register: () => Promise.reject(new DOMException('no', 'SecurityError')) });
    expect(await turnOnPush()).toBe('address');
  });

  it.each([
    ['refuses the device', { put: 400 }],
    ['sends no notifications', { key: 503 }],
    ['does not answer the key', { key: 500 }],
  ])('leaves no subscription behind when the server %s', async (_, statuses) => {
    servePush(statuses);
    const browser = openPushBrowser();
    await expect(turnOnPush()).rejects.toThrow();
    expect(browser.held()).toBeNull();
    expect(await readPushSupport()).toBe('ready');
  });
});

describe('turnOffPush', () => {
  it('removes the device, then the subscription', async () => {
    const writes = servePush();
    const browser = openPushBrowser();
    await turnOnPush();
    await turnOffPush();
    expect(writes[1]).toEqual(removedPush());
    expect(browser.held()).toBeNull();
    expect(await readPushSupport()).toBe('ready');
  });

  it('is still on when the server could not forget the device', async () => {
    servePush({ delete: 500 });
    const browser = openPushBrowser();
    await turnOnPush();
    await expect(turnOffPush()).rejects.toThrow('500');
    expect(browser.held()).not.toBeNull();
    expect(await readPushSupport()).toBe('on');
  });

  it('does nothing in a browser that was never on', async () => {
    const writes = servePush();
    await turnOffPush();
    expect(writes).toEqual([]);
  });
});

// The server takes 800 ms for each answer: the read asks for the key, then saves.
describe('one change at a time', () => {
  const reads = [
    ['readPushSupport', readPushSupport],
    ['keepPushSaved', keepPushSaved],
  ] as const;

  it.each(
    reads.flatMap(([name, read]) =>
      [0, 700, 850, 1500, 1700].map((ms) => [ms, name, read] as const),
    ),
  )('is off when it is turned off %i ms into %s', async (ms, _, read) => {
    vi.useFakeTimers();
    const writes = servePush({ delay: 800 });
    const browser = openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
    localStorage.setItem('aura.push.device', '0b0e7a52-6f0e-4a53-9f43-0d6d2a3a8f11');
    const reading = read();
    await vi.advanceTimersByTimeAsync(ms);
    const off = turnOffPush();
    await vi.advanceTimersByTimeAsync(10_000);
    await Promise.all([reading, off]);
    expect(browser.held()).toBeNull();
    expect(browser.subscribe).not.toHaveBeenCalled();
    expect(writes.at(-1)).toEqual(removedPush());
    expect(await readPushSupport()).toBe('ready');
  });

  it.each(reads)(
    'looks at the subscription again after waiting for an off: %s',
    async (_, read) => {
      vi.useFakeTimers();
      const writes = servePush({ delay: 800 });
      const browser = openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
      localStorage.setItem('aura.push.device', '0b0e7a52-6f0e-4a53-9f43-0d6d2a3a8f11');
      const off = turnOffPush();
      await vi.advanceTimersByTimeAsync(100);
      const reading = read();
      await vi.advanceTimersByTimeAsync(10_000);
      await Promise.all([off, reading]);
      expect(browser.held()).toBeNull();
      expect(writes).toEqual([removedPush()]);
    },
  );

  it('is off when the read it waited for had yet to name the device', async () => {
    vi.useFakeTimers();
    const writes = servePush({ delay: 800 });
    const browser = openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
    const reading = keepPushSaved();
    await vi.advanceTimersByTimeAsync(100);
    const off = turnOffPush();
    await vi.advanceTimersByTimeAsync(10_000);
    await Promise.all([reading, off]);
    expect(browser.held()).toBeNull();
    expect(writes).toEqual([renewedPush(1), removedPush()]);
  });

  // A worker still being installed must not hold an off, nor the sign-out that calls it.
  it('waits for the worker to be active only to subscribe', async () => {
    const writes = servePush();
    openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
    Object.defineProperty(navigator.serviceWorker, 'ready', {
      value: new Promise(() => undefined),
    });
    expect(await readPushSupport()).toBe('on');
    await turnOffPush();
    expect(writes).toEqual([renewedPush(1), removedPush()]);
  });

  it('is on when it is turned on right after an off', async () => {
    const writes = servePush();
    const browser = openPushBrowser({ permission: 'granted' });
    await turnOnPush();
    expect(await Promise.all([turnOffPush(), turnOnPush()])).toEqual([undefined, 'on']);
    expect(browser.held()).not.toBeNull();
    expect(writes).toEqual([savedPush(1), removedPush(), savedPush(2)]);
  });

  it('goes on after a change that failed', async () => {
    servePush({ delete: 500 });
    openPushBrowser({ permission: 'granted' });
    await turnOnPush();
    await expect(turnOffPush()).rejects.toThrow('500');
    expect(await readPushSupport()).toBe('on');
  });
});

describe('keepPushSaved', () => {
  it('saves the subscription again at each start, under the same device', async () => {
    const writes = servePush();
    openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
    await keepPushSaved();
    await keepPushSaved();
    expect(writes).toEqual([renewedPush(1), renewedPush(1)]);
  });

  it('subscribes again when the install changed its key', async () => {
    const writes = servePush();
    const { subscribe } = openPushBrowser({
      permission: 'granted',
      subscribed: new ArrayBuffer(65),
    });
    await keepPushSaved();
    expect(subscribe).toHaveBeenCalledOnce();
    expect(writes).toEqual([renewedPush(2)]);
  });

  it('never asks, and says nothing when it fails', async () => {
    const writes = servePush();
    const { notification } = openPushBrowser();
    await keepPushSaved();
    expect(notification.requestPermission).not.toHaveBeenCalled();
    expect(writes).toEqual([]);
    servePush({ put: 500 });
    openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
    await expect(keepPushSaved()).resolves.toBeUndefined();
  });
});

// Until the new worker is active the old one, which may show no notification, answers for the page.
describe('a newer worker on its way', () => {
  const settled = () => vi.advanceTimersByTimeAsync(100);
  beforeEach(() => {
    vi.useFakeTimers();
  });

  it.each(['installing', 'waiting'] as const)(
    'subscribes only once the %s worker is activated',
    async (pending) => {
      const writes = servePush();
      const browser = openPushBrowser({ pending });
      const on = turnOnPush();
      for (const state of ['installed', 'activating'] as const) {
        await settled();
        browser.step(state);
        await settled();
        expect(browser.subscribe).not.toHaveBeenCalled();
        expect(writes).toEqual([]);
      }
      browser.step('activated');
      expect(await on).toBe('on');
      expect(writes).toEqual([savedPush(1)]);
    },
  );

  it('goes on with the active worker when the newer one turns redundant', async () => {
    const writes = servePush();
    const browser = openPushBrowser({ pending: 'installing' });
    const on = turnOnPush();
    await settled();
    expect(browser.subscribe).not.toHaveBeenCalled();
    browser.step('redundant');
    expect(await on).toBe('on');
    expect(writes).toEqual([savedPush(1)]);
  });

  // With no active worker `ready` never answers, and it is awaited holding the lock.
  it('fails, holding nothing, when the first worker turns redundant', async () => {
    const writes = servePush();
    const browser = openPushBrowser({ pending: 'installing', active: false });
    Object.defineProperty(navigator.serviceWorker, 'ready', {
      value: new Promise(() => undefined),
    });
    const on = expect(turnOnPush()).rejects.toThrow('worker');
    await settled();
    browser.step('redundant');
    await on;
    await turnOffPush();
    expect(writes).toEqual([]);
  });

  it('holds no read of a device that is on', async () => {
    const writes = servePush();
    openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES, pending: 'installing' });
    expect(await readPushSupport()).toBe('on');
    expect(writes).toEqual([renewedPush(1)]);
  });

  it('holds no read while a device is being turned on', async () => {
    servePush();
    const browser = openPushBrowser({ pending: 'installing' });
    const on = turnOnPush();
    await settled();
    expect(await readPushSupport()).toBe('ready');
    browser.step('activated');
    await on;
  });

  it('holds no off, and an off pressed meanwhile wins', async () => {
    const writes = servePush();
    const browser = openPushBrowser({ pending: 'installing' });
    const on = turnOnPush();
    await settled();
    await turnOffPush();
    browser.step('activated');
    expect(await on).toBe('ready');
    expect(browser.subscribe).not.toHaveBeenCalled();
    expect(writes).toEqual([]);
  });

  it('takes an on pressed after that off', async () => {
    const writes = servePush();
    const browser = openPushBrowser({ pending: 'installing' });
    const first = turnOnPush();
    await settled();
    await turnOffPush();
    const second = turnOnPush();
    await settled();
    browser.step('activated');
    expect(await Promise.all([first, second])).toEqual(['ready', 'on']);
    expect(browser.subscribe).toHaveBeenCalledOnce();
    expect(writes).toEqual([savedPush(1)]);
  });

  it('is turned off by another tab too', async () => {
    const writes = servePush();
    const browser = openPushBrowser({ pending: 'installing' });
    const on = turnOnPush();
    await settled();
    vi.resetModules();
    const otherTab = await import('../pushDevice');
    await otherTab.turnOffPush();
    browser.step('activated');
    expect(await on).toBe('ready');
    expect(writes).toEqual([]);
  });

  it('makes one device of two presses, and of a second tab', async () => {
    const writes = servePush();
    const browser = openPushBrowser({ pending: 'installing' });
    const presses = [turnOnPush(), turnOnPush()];
    vi.resetModules();
    const otherTab = await import('../pushDevice');
    presses.push(otherTab.turnOnPush());
    await settled();
    browser.step('activated');
    expect(await Promise.all(presses)).toEqual(['on', 'on', 'on']);
    expect(browser.notification.requestPermission).toHaveBeenCalledTimes(2);
    expect(browser.subscribe).toHaveBeenCalledOnce();
    expect(writes).toEqual([savedPush(1), savedPush(1)]);
  });
});
