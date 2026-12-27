import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  closePushBrowser,
  leftPush,
  openPushBrowser,
  PUSH_KEY_BYTES,
  removedPush,
  renewedPush,
  savedPush,
  servePush,
} from '../../../test/pushBrowser';
import { keepPushSaved, leavePush, readPushSupport, turnOffPush, turnOnPush } from '../pushDevice';

// Whoever had the notifications on here has them again at their next sign-in, with nothing to press.

/** The server, whose person and answers a test changes as people sign in and out. */
function serveAda() {
  const server: { person: string; put?: number; refusal?: string; delete?: number } = {
    person: 'ada',
  };
  return { server, writes: servePush(server) };
}

beforeEach(() => {
  localStorage.clear();
});

afterEach(() => {
  vi.restoreAllMocks();
  closePushBrowser();
});

describe('after a sign-out', () => {
  it('comes back by itself when the same person signs in', async () => {
    const { writes } = serveAda();
    const browser = openPushBrowser();
    await turnOnPush();
    await leavePush();
    expect(browser.held()).toBeNull();
    await keepPushSaved();
    expect(browser.held()).not.toBeNull();
    // A renewal, so that the server sends no welcome.
    expect(writes).toEqual([savedPush(1), leftPush(), renewedPush(2)]);
    expect(await readPushSupport()).toBe('on');
    expect(browser.notification.requestPermission).toHaveBeenCalledOnce();
  });

  it('turns nothing on for another person, and comes back for the first', async () => {
    const { server, writes } = serveAda();
    const browser = openPushBrowser();
    await turnOnPush();
    await leavePush();
    server.person = 'bruno';
    expect(await readPushSupport()).toBe('ready');
    await leavePush();
    expect(browser.held()).toBeNull();
    expect(writes.filter(([write]) => write.startsWith('PUT'))).toEqual([savedPush(1)]);
    server.person = 'ada';
    expect(await readPushSupport()).toBe('on');
  });

  it('gives each of two people their own back', async () => {
    const { server, writes } = serveAda();
    openPushBrowser();
    await turnOnPush();
    await leavePush();
    server.person = 'bruno';
    await turnOnPush();
    await leavePush();
    for (const person of ['ada', 'bruno']) {
      server.person = person;
      expect(await readPushSupport()).toBe('on');
      expect(writes.at(-1)?.[0]).toContain('renew=1');
      await leavePush();
    }
  });

  it('stays off when the person had turned it off by hand', async () => {
    const { writes } = serveAda();
    const browser = openPushBrowser();
    await turnOnPush();
    await turnOffPush();
    await leavePush();
    expect(await readPushSupport()).toBe('ready');
    expect(browser.held()).toBeNull();
    expect(writes).toEqual([savedPush(1), removedPush(), leftPush()]);
  });

  it('stays off when the device was removed from another one', async () => {
    const { server, writes } = serveAda();
    const browser = openPushBrowser();
    await turnOnPush();
    server.put = 409;
    server.refusal = 'push_device_removed';
    await leavePush();
    expect(await readPushSupport()).toBe('ready');
    expect(browser.held()).toBeNull();
    // Told once, it asks no more.
    const asked = writes.length;
    expect(await readPushSupport()).toBe('ready');
    expect(writes).toHaveLength(asked);
  });

  it.each([
    ['default', 'ready'],
    ['denied', 'blocked'],
  ] as const)('stays off and asks nothing when the permission is %s', async (permission, state) => {
    const { writes } = serveAda();
    const browser = openPushBrowser();
    await turnOnPush();
    await leavePush();
    browser.notification.permission = permission;
    const asked = writes.length;
    expect(await readPushSupport()).toBe(state);
    expect(browser.notification.requestPermission).toHaveBeenCalledOnce();
    expect(browser.subscribe).toHaveBeenCalledOnce();
    expect(writes).toHaveLength(asked);
    // Given again, by whoever holds the browser now, it brings back nobody's.
    browser.notification.permission = 'granted';
    expect(await readPushSupport()).toBe('ready');
    expect(writes).toHaveLength(asked);
  });

  it('forgets everybody once the permission is gone, whoever is signed in', async () => {
    const { server } = serveAda();
    const browser = openPushBrowser();
    await turnOnPush();
    await leavePush();
    server.person = 'bruno';
    browser.notification.permission = 'denied';
    expect(await readPushSupport()).toBe('blocked');
    browser.notification.permission = 'granted';
    server.person = 'ada';
    expect(await readPushSupport()).toBe('ready');
    expect(browser.held()).toBeNull();
  });

  it('is off, to be turned on, while the push service cannot be reached, and tries again', async () => {
    serveAda();
    const browser = openPushBrowser();
    await turnOnPush();
    await leavePush();
    browser.subscribe.mockRejectedValueOnce(new DOMException('push service error', 'AbortError'));
    expect(await readPushSupport()).toBe('ready');
    expect(await readPushSupport()).toBe('on');
  });

  it('is off, to be turned on, while the server cannot be reached, and tries again', async () => {
    serveAda();
    openPushBrowser();
    await turnOnPush();
    await leavePush();
    const online = globalThis.fetch;
    vi.stubGlobal('fetch', () => Promise.reject(new TypeError('offline')));
    expect(await readPushSupport()).toBe('ready');
    vi.stubGlobal('fetch', online);
    expect(await readPushSupport()).toBe('on');
  });

  it('comes back when the server could not be told of the sign-out', async () => {
    const { server } = serveAda();
    const browser = openPushBrowser();
    await turnOnPush();
    server.delete = 500;
    await leavePush();
    expect(browser.held()).toBeNull();
    expect(await readPushSupport()).toBe('on');
  });

  it('comes back after a sign-out made offline', async () => {
    serveAda();
    openPushBrowser();
    await turnOnPush();
    const online = globalThis.fetch;
    vi.stubGlobal('fetch', () => Promise.reject(new TypeError('offline')));
    await leavePush();
    vi.stubGlobal('fetch', online);
    expect(await readPushSupport()).toBe('on');
  });

  it('makes one subscription of two tabs that start at once', async () => {
    serveAda();
    const browser = openPushBrowser();
    await turnOnPush();
    await leavePush();
    vi.resetModules();
    const otherTab = await import('../pushDevice');
    expect(await Promise.all([readPushSupport(), otherTab.readPushSupport()])).toEqual([
      'on',
      'on',
    ]);
    expect(browser.subscribe).toHaveBeenCalledTimes(2);
  });

  it('costs only the memory where the storage refuses it', async () => {
    serveAda();
    openPushBrowser();
    localStorage.setItem('aura.push.device', 'd-1');
    const keep = localStorage.setItem.bind(localStorage);
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation((key, value) => {
      if (key.startsWith('aura.push.on.')) throw new DOMException('quota', 'QuotaExceededError');
      keep(key, value);
    });
    expect(await turnOnPush()).toBe('on');
    await leavePush();
    expect(await readPushSupport()).toBe('ready');
  });
});

describe('coming back', () => {
  it('ends when the person signs out, or turns it off, meanwhile', async () => {
    const { writes } = serveAda();
    const browser = openPushBrowser();
    await turnOnPush();
    await leavePush();
    const reading = readPushSupport();
    await Promise.all([reading, leavePush()]);
    expect(browser.held()).toBeNull();
    expect(writes.at(-1)).toEqual(leftPush());
  });

  // The browser threw its worker away: an off must not wait for the new one.
  it('holds nobody while a worker is installed', async () => {
    const { writes } = serveAda();
    openPushBrowser();
    await turnOnPush();
    await leavePush();
    const browser = openPushBrowser({
      permission: 'granted',
      pending: 'installing',
      active: false,
    });
    const starting = keepPushSaved();
    await turnOffPush();
    browser.step('redundant');
    await starting;
    expect(browser.subscribe).not.toHaveBeenCalled();
    expect(writes.at(-1)).toEqual(removedPush());
  });
});

// A session that ended without a sign-out leaves its person's subscription in the browser.
describe('a subscription another person left', () => {
  it('goes, and turns nothing on for who signs in', async () => {
    const { server, writes } = serveAda();
    const browser = openPushBrowser();
    await turnOnPush();
    server.person = 'bruno';
    expect(await readPushSupport()).toBe('ready');
    expect(browser.held()).toBeNull();
    expect(writes).toEqual([savedPush(1)]);
    server.person = 'ada';
    expect(await readPushSupport()).toBe('on');
  });

  it('is renewed for who had the notifications on here too', async () => {
    const { server, writes } = serveAda();
    openPushBrowser();
    await turnOnPush();
    server.person = 'bruno';
    await turnOnPush();
    server.person = 'ada';
    expect(await readPushSupport()).toBe('on');
    expect(writes.at(-1)).toEqual(renewedPush(1));
  });

  it('is kept as this person’s where nothing is remembered', async () => {
    const { writes } = serveAda();
    openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
    expect(await readPushSupport()).toBe('on');
    expect(writes).toEqual([renewedPush(1)]);
  });
});
