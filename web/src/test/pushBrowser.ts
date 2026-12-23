import { vi } from 'vitest';

// A browser that can subscribe to notifications, and the server its device is saved on. The server
// is fetch itself: what it is asked is the wire's own words.

export const PUSH_KEY = 'BKe_-key';
export const PUSH_KEY_BYTES = Uint8Array.from(atob('BKe/+key'), (char) =>
  char.charCodeAt(0),
).buffer;

interface PushBrowser {
  readonly permission?: NotificationPermission;
  /** What the person answers to the question. */
  readonly answer?: NotificationPermission;
  /** The key of a subscription the browser already holds. */
  readonly subscribed?: ArrayBuffer;
  readonly register?: () => Promise<unknown>;
  /** A newer worker the browser has not finished putting in place. */
  readonly pending?: 'installing' | 'waiting';
  /** False at a first install, where no worker is active yet. */
  readonly active?: boolean;
}

function pendingWorker(state: ServiceWorkerState) {
  const worker = Object.assign(new EventTarget(), {
    state,
    step: (next: ServiceWorkerState) => {
      worker.state = next;
      worker.dispatchEvent(new Event('statechange'));
    },
  });
  return worker;
}

function subscription(endpoint: string, key: ArrayBuffer, drop: () => void) {
  return {
    options: { applicationServerKey: key },
    toJSON: () => ({ endpoint, expirationTime: null, keys: { p256dh: 'BP', auth: 'QQ' } }),
    unsubscribe: () => {
      drop();
      return Promise.resolve(true);
    },
  };
}

export function openPushBrowser({
  permission = 'default',
  answer = 'granted',
  subscribed,
  register,
  pending,
  active = true,
}: PushBrowser = {}) {
  let held: ReturnType<typeof subscription> | null = null;
  let made = 0;
  const hold = (key: ArrayBuffer) => {
    made += 1;
    held = subscription(`https://fcm.googleapis.com/fcm/send/${String(made)}`, key, () => {
      held = null;
    });
    return held;
  };
  if (subscribed !== undefined) hold(subscribed);
  const subscribe = vi.fn(() => Promise.resolve(held ?? hold(PUSH_KEY_BYTES)));
  const newer =
    pending === undefined
      ? null
      : pendingWorker(pending === 'installing' ? 'installing' : 'installed');
  const worker = {
    active: active ? {} : null,
    installing: pending === 'installing' ? newer : null,
    waiting: pending === 'waiting' ? newer : null,
    pushManager: { getSubscription: () => Promise.resolve(held), subscribe },
  };
  const notification = {
    permission,
    requestPermission: vi.fn(() => {
      notification.permission = answer;
      return Promise.resolve(answer);
    }),
  };
  vi.stubGlobal('isSecureContext', true);
  vi.stubGlobal('PushManager', {});
  vi.stubGlobal('Notification', notification);
  // The Web Locks API as the browser keeps it: one holder at a time, in the order they asked.
  let turn: Promise<unknown> = Promise.resolve();
  setNavigator('locks', {
    request: (_: string, work: () => Promise<unknown>) => {
      const mine = turn.then(work, work);
      turn = mine;
      return mine;
    },
  });
  setNavigator('serviceWorker', {
    register: register ?? (() => Promise.resolve(worker)),
    ready: Promise.resolve(worker),
    getRegistration: () => Promise.resolve(worker),
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  });
  return {
    subscribe,
    notification,
    held: () => held,
    step: (next: ServiceWorkerState) => newer?.step(next),
  };
}

export function setNavigator(name: 'locks' | 'serviceWorker' | 'standalone', value: unknown) {
  Object.defineProperty(navigator, name, { configurable: true, value });
}

export function closePushBrowser() {
  vi.unstubAllGlobals();
  for (const name of ['locks', 'serviceWorker', 'standalone']) {
    Reflect.deleteProperty(navigator, name);
  }
}

interface PushServer {
  readonly key?: number;
  readonly put?: number;
  readonly delete?: number;
  /** How long each answer takes, in milliseconds. */
  readonly delay?: number;
}

/** Answers with the given statuses; returns the writes it was asked for, method and path first. */
export function servePush(answers: PushServer = {}) {
  const writes: [string, unknown][] = [];
  const answer = async (status: number, body: unknown) => {
    if (answers.delay !== undefined) {
      await new Promise((resolve) => setTimeout(resolve, answers.delay));
    }
    return new Response(status === 204 ? null : JSON.stringify(body), { status });
  };
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === undefined) return answer(answers.key ?? 200, { publicKey: PUSH_KEY });
      writes.push([
        `${init.method} ${url}`,
        typeof init.body === 'string' ? JSON.parse(init.body) : undefined,
      ]);
      return answer((init.method === 'PUT' ? answers.put : answers.delete) ?? 204, {});
    }),
  );
  return writes;
}

const devicePath = () => `/api/push/devices/${localStorage.getItem('aura.push.device') ?? '-'}`;

/** The write that saves the browser's n-th subscription. */
export function savedPush(n: number) {
  return [
    `PUT ${devicePath()}`,
    {
      endpoint: `https://fcm.googleapis.com/fcm/send/${String(n)}`,
      keys: { p256dh: 'BP', auth: 'QQ' },
    },
  ];
}

/** The write that removes the device. */
export function removedPush() {
  return [`DELETE ${devicePath()}`, undefined];
}
