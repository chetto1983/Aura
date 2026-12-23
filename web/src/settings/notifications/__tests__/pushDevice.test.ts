import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { keepPushSaved, readPushSupport, turnOffPush, turnOnPush } from '../pushDevice';

// The browser is a fake one, and the server is fetch itself: what it is asked is the wire's words.

const KEY = 'BKe_-key';
const KEY_BYTES = Uint8Array.from(atob('BKe/+key'), (char) => char.charCodeAt(0)).buffer;

function subscription(endpoint: string, key: ArrayBuffer, unsubscribe: () => void) {
  return {
    options: { applicationServerKey: key },
    toJSON: () => ({ endpoint, expirationTime: null, keys: { p256dh: 'BP', auth: 'QQ' } }),
    unsubscribe: vi.fn(() => {
      unsubscribe();
      return Promise.resolve(true);
    }),
  };
}

type FakeSubscription = ReturnType<typeof subscription>;

interface FakeBrowser {
  permission?: NotificationPermission;
  answer?: NotificationPermission;
  /** The key of a subscription it already holds. */
  subscribed?: ArrayBuffer;
  register?: () => Promise<unknown>;
}

function openBrowser({ permission = 'default', answer, subscribed, register }: FakeBrowser = {}) {
  let held: FakeSubscription | null = null;
  const hold = (key: ArrayBuffer) => {
    held = subscription(`https://fcm.googleapis.com/fcm/send/${String(made++)}`, key, () => {
      held = null;
    });
    return held;
  };
  let made = 1;
  if (subscribed !== undefined) hold(subscribed);
  const subscribe = vi.fn(() => Promise.resolve(held ?? hold(KEY_BYTES)));
  const worker = {
    pushManager: { getSubscription: vi.fn(() => Promise.resolve(held)), subscribe },
  };
  vi.stubGlobal('isSecureContext', true);
  vi.stubGlobal('PushManager', {});
  const notification = {
    permission,
    requestPermission: vi.fn(() => {
      notification.permission = answer ?? 'granted';
      return Promise.resolve(notification.permission);
    }),
  };
  vi.stubGlobal('Notification', notification);
  Object.defineProperty(navigator, 'serviceWorker', {
    configurable: true,
    value: {
      register: vi.fn(register ?? (() => Promise.resolve(worker))),
      ready: Promise.resolve(worker),
      getRegistration: () => Promise.resolve(worker),
    },
  });
  return { subscribe, notification, held: () => held };
}

/** Answers each call of the server; what it was asked to write is kept, method and path first. */
function serve(statuses: { key?: number; put?: number; delete?: number } = {}) {
  const writes: [string, unknown][] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === undefined) {
        const status = statuses.key ?? 200;
        return Promise.resolve(new Response(JSON.stringify({ publicKey: KEY }), { status }));
      }
      writes.push([
        `${init.method} ${url}`,
        typeof init.body === 'string' ? JSON.parse(init.body) : undefined,
      ]);
      const status = (init.method === 'PUT' ? statuses.put : statuses.delete) ?? 204;
      return Promise.resolve(new Response(status === 204 ? null : '{}', { status }));
    }),
  );
  return writes;
}

const devicePath = () => `/api/push/devices/${localStorage.getItem('aura.push.device') ?? '-'}`;
const saved = (n: number) => [
  `PUT ${devicePath()}`,
  {
    endpoint: `https://fcm.googleapis.com/fcm/send/${String(n)}`,
    keys: { p256dh: 'BP', auth: 'QQ' },
  },
];

beforeEach(() => {
  localStorage.clear();
});

afterEach(() => {
  vi.unstubAllGlobals();
  Reflect.deleteProperty(navigator, 'serviceWorker');
  Reflect.deleteProperty(navigator, 'standalone');
});

describe('readPushSupport', () => {
  it('is address where the browser refuses the worker, or the page is not secure', async () => {
    serve();
    openBrowser({
      register: () => Promise.reject(new DOMException('SSL certificate error', 'SecurityError')),
    });
    expect(await readPushSupport()).toBe('address');
    openBrowser();
    vi.stubGlobal('isSecureContext', false);
    expect(await readPushSupport()).toBe('address');
  });

  it('does not take another failure of the worker for the address', async () => {
    openBrowser({ register: () => Promise.reject(new TypeError('offline')) });
    await expect(readPushSupport()).rejects.toThrow('offline');
  });

  it('is home-screen in a tab of an iPhone, and unsupported without push elsewhere', async () => {
    openBrowser();
    Reflect.deleteProperty(window, 'PushManager');
    expect(await readPushSupport()).toBe('unsupported');
    Object.defineProperty(navigator, 'standalone', { configurable: true, value: false });
    expect(await readPushSupport()).toBe('home-screen');
    Object.defineProperty(navigator, 'standalone', { configurable: true, value: true });
    expect(await readPushSupport()).toBe('unsupported');
  });

  it('is unsupported in a browser with no workers', async () => {
    openBrowser();
    Reflect.deleteProperty(navigator, 'serviceWorker');
    expect(await readPushSupport()).toBe('unsupported');
  });

  it('is blocked when refused, and ready without a subscription', async () => {
    const writes = serve();
    openBrowser({ permission: 'denied' });
    expect(await readPushSupport()).toBe('blocked');
    openBrowser();
    expect(await readPushSupport()).toBe('ready');
    openBrowser({ permission: 'granted' });
    expect(await readPushSupport()).toBe('ready');
    expect(writes).toEqual([]);
  });

  it('is on only once the server has the subscription for who is signed in', async () => {
    const writes = serve();
    openBrowser({ permission: 'granted', subscribed: KEY_BYTES });
    expect(await readPushSupport()).toBe('on');
    expect(writes).toEqual([saved(1)]);
    serve({ put: 500 });
    await expect(readPushSupport()).rejects.toThrow('500');
  });
});

describe('turnOnPush', () => {
  it('subscribes with the server key and saves the device', async () => {
    const writes = serve();
    const { subscribe } = openBrowser();
    expect(await turnOnPush()).toBe('on');
    expect(subscribe).toHaveBeenCalledExactlyOnceWith({
      userVisibleOnly: true,
      applicationServerKey: KEY,
    });
    expect(writes).toEqual([saved(1)]);
  });

  it('asks before anything else, inside the press', () => {
    const fetches = serve();
    const { notification } = openBrowser({ answer: 'default' });
    void turnOnPush();
    expect(notification.requestPermission).toHaveBeenCalledOnce();
    expect(fetches).toEqual([]);
  });

  it('makes one device of two presses at once, and can be pressed again later', async () => {
    const writes = serve();
    const { notification } = openBrowser();
    expect(await Promise.all([turnOnPush(), turnOnPush()])).toEqual(['on', 'on']);
    expect(notification.requestPermission).toHaveBeenCalledOnce();
    expect(writes).toHaveLength(1);
    await turnOnPush();
    expect(writes).toHaveLength(2);
    expect(writes[1]).toEqual(writes[0]);
  });

  it('is ready again when the question is closed, blocked when it is refused', async () => {
    const writes = serve();
    openBrowser({ answer: 'default' });
    expect(await turnOnPush()).toBe('ready');
    openBrowser({ answer: 'denied' });
    expect(await turnOnPush()).toBe('blocked');
    expect(writes).toEqual([]);
  });

  it('is address where the browser refuses the worker', async () => {
    openBrowser({ register: () => Promise.reject(new DOMException('no', 'SecurityError')) });
    expect(await turnOnPush()).toBe('address');
  });

  it.each([
    ['refuses the device', { put: 400 }],
    ['sends no notifications', { key: 503 }],
    ['does not answer the key', { key: 500 }],
  ])('leaves no subscription behind when the server %s', async (_, statuses) => {
    serve(statuses);
    const browser = openBrowser();
    await expect(turnOnPush()).rejects.toThrow();
    expect(browser.held()).toBeNull();
    expect(await readPushSupport()).toBe('ready');
  });
});

describe('turnOffPush', () => {
  it('removes the device, then the subscription', async () => {
    const writes = serve();
    const browser = openBrowser();
    await turnOnPush();
    await turnOffPush();
    expect(writes[1]).toEqual([`DELETE ${devicePath()}`, undefined]);
    expect(browser.held()).toBeNull();
    expect(await readPushSupport()).toBe('ready');
  });

  it('is still on when the server could not forget the device', async () => {
    serve({ delete: 500 });
    const browser = openBrowser();
    await turnOnPush();
    await expect(turnOffPush()).rejects.toThrow('500');
    expect(browser.held()).not.toBeNull();
    expect(await readPushSupport()).toBe('on');
  });

  it('does nothing in a browser that was never on', async () => {
    const writes = serve();
    await turnOffPush();
    expect(writes).toEqual([]);
  });
});

describe('keepPushSaved', () => {
  it('saves the subscription again at each start, under the same device', async () => {
    const writes = serve();
    openBrowser({ permission: 'granted', subscribed: KEY_BYTES });
    await keepPushSaved();
    await keepPushSaved();
    expect(writes).toEqual([saved(1), saved(1)]);
  });

  it('subscribes again when the install changed its key', async () => {
    const writes = serve();
    const { subscribe } = openBrowser({ permission: 'granted', subscribed: new ArrayBuffer(65) });
    await keepPushSaved();
    expect(subscribe).toHaveBeenCalledOnce();
    expect(writes).toEqual([saved(2)]);
  });

  it('never asks, and says nothing when it fails', async () => {
    const writes = serve();
    const { notification } = openBrowser();
    await keepPushSaved();
    expect(notification.requestPermission).not.toHaveBeenCalled();
    expect(writes).toEqual([]);
    serve({ put: 500 });
    openBrowser({ permission: 'granted', subscribed: KEY_BYTES });
    await expect(keepPushSaved()).resolves.toBeUndefined();
  });
});
