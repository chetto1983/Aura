import { readFileSync } from 'node:fs';
import { runInNewContext } from 'node:vm';
import { describe, expect, it, vi } from 'vitest';

// web/pwa/push-worker.js run as the browser runs it: a script in a worker's global scope.

const ORIGIN = 'https://aura.example.it';
const SOURCE = readFileSync('pwa/push-worker.js', 'utf8');

interface FakeWindow {
  readonly url: string;
  readonly frameType: string;
  readonly focused: boolean;
  readonly focus: ReturnType<typeof vi.fn>;
  readonly postMessage: ReturnType<typeof vi.fn>;
}

function page(focused = false, frameType = 'top-level', path = '/'): FakeWindow {
  return {
    url: ORIGIN + path,
    frameType,
    focused,
    focus: vi.fn(() => Promise.resolve()),
    postMessage: vi.fn(),
  };
}

function startWorker(windows: readonly FakeWindow[] = []) {
  const listeners = new Map<string, (event: unknown) => void>();
  const self = {
    location: { origin: ORIGIN },
    addEventListener: (type: string, listener: (event: unknown) => void) => {
      listeners.set(type, listener);
    },
    registration: {
      showNotification: vi.fn(() => Promise.resolve()),
      getNotifications: vi.fn((_filter?: { tag: string }): Promise<{ timestamp: number }[]> =>
        Promise.resolve([]),
      ),
      pushManager: { subscribe: vi.fn(() => Promise.resolve()) },
    },
    clients: {
      matchAll: vi.fn(() => Promise.resolve(windows)),
      openWindow: vi.fn(() => Promise.resolve()),
    },
  };
  runInNewContext(SOURCE, { self, URL });
  const fire = async (type: string, event: object) => {
    const waits: unknown[] = [];
    listeners.get(type)?.({ ...event, waitUntil: (wait: unknown) => waits.push(wait) });
    await Promise.all(waits);
    return waits.length;
  };
  return { self, fire, listeners };
}

function pushed(text: string) {
  return { data: { json: () => JSON.parse(text) as unknown } };
}

function tapped(path: string) {
  const close = vi.fn();
  return { close, event: { notification: { close, data: { path } } } };
}

describe('the push part of the worker', () => {
  it('shows what Aura sent, and keeps where it points', async () => {
    const { self, fire } = startWorker();
    await fire(
      'push',
      pushed(
        JSON.stringify({
          web_push: 8030,
          notification: {
            title: 'Aura aspetta la tua conferma',
            body: 'Invia un messaggio',
            navigate: `${ORIGIN}/c/42?a=1#b`,
            lang: 'it',
            tag: 'waiting-42',
          },
        }),
      ),
    );
    expect(self.registration.showNotification).toHaveBeenCalledExactlyOnceWith(
      'Aura aspetta la tua conferma',
      {
        body: 'Invia un messaggio',
        tag: 'waiting-42',
        lang: 'it',
        renotify: false,
        icon: '/pwa-192.png',
        data: { path: '/c/42?a=1#b' },
      },
    );
  });

  const card = pushed('{"notification":{"title":"Conferma","tag":"waiting-42"}}');

  it.each([
    ['replaces one just shown without ringing again', 5_000, false],
    ['rings again over one older than a minute', 61_000, true],
  ])('%s', async (_, age, renotify) => {
    const { self, fire } = startWorker();
    self.registration.getNotifications.mockResolvedValue([{ timestamp: Date.now() - age }]);
    await fire('push', card);
    expect(self.registration.getNotifications).toHaveBeenCalledExactlyOnceWith({
      tag: 'waiting-42',
    });
    expect(self.registration.showNotification).toHaveBeenCalledExactlyOnceWith(
      'Conferma',
      expect.objectContaining({ tag: 'waiting-42', renotify }),
    );
  });

  it('shows and rings two reminders of one conversation in the same minute', async () => {
    const { self, fire } = startWorker();
    const shown: string[] = [];
    self.registration.getNotifications.mockImplementation((filter?: { tag: string }) =>
      Promise.resolve(
        shown.filter((tag) => tag === filter?.tag).map(() => ({ timestamp: Date.now() })),
      ),
    );
    for (const run of ['run-42-a', 'run-42-b']) {
      await fire('push', pushed(`{"notification":{"title":"Promemoria","tag":"${run}"}}`));
      // Neither takes the place of one on screen, so the browser rings for each.
      expect(shown).not.toContain(run);
      expect(self.registration.showNotification).toHaveBeenLastCalledWith(
        'Promemoria',
        expect.objectContaining({ tag: run }),
      );
      shown.push(run);
    }
    expect(shown).toHaveLength(2);
  });

  it('shows the notice when the ones on screen cannot be read', async () => {
    const { self, fire } = startWorker();
    self.registration.getNotifications.mockRejectedValue(new TypeError('unavailable'));
    await fire('push', card);
    expect(self.registration.showNotification).toHaveBeenCalledExactlyOnceWith(
      'Conferma',
      expect.objectContaining({ renotify: false }),
    );
  });

  it.each([
    ['no text', { data: null }],
    ['text that is not JSON', pushed('x')],
    ['another shape', pushed('{"title":"Vinci un premio"}')],
    ['an empty title', pushed('{"notification":{"title":""}}')],
    ['null', pushed('null')],
  ])('shows "Aura" for a push that is not its own: %s', async (_, event) => {
    const { self, fire } = startWorker();
    await fire('push', event);
    expect(self.registration.getNotifications).not.toHaveBeenCalled();
    expect(self.registration.showNotification).toHaveBeenCalledExactlyOnceWith(
      'Aura',
      // A browser refuses renotify without a tag.
      expect.objectContaining({ body: '', tag: '', renotify: false, data: { path: '/' } }),
    );
  });

  it('leaves a declarative message to the browser that shows it by itself', async () => {
    const { self, fire } = startWorker();
    await fire('push', { data: null, notification: { title: 'Notifiche attive' } });
    expect(self.registration.showNotification).not.toHaveBeenCalled();
  });

  it.each([
    'https://evil.example/c/42',
    'https://aura.example.it.evil.example/',
    'http://aura.example.it/c/42',
    'https://aura.example.it//evil.example/x',
    'https://aura.example.it/\\evil.example/x',
    'javascript:alert(1)',
    'https://',
    7,
  ])('opens home instead of %s', async (navigate) => {
    const { self, fire } = startWorker();
    await fire('push', pushed(JSON.stringify({ notification: { title: 'x', navigate } })));
    expect(self.registration.showNotification).toHaveBeenCalledExactlyOnceWith(
      'x',
      expect.objectContaining({ data: { path: '/' } }),
    );
  });

  it('brings the open cockpit forward and tells it where to go', async () => {
    const mail = page(true, 'nested');
    const behind = page();
    const front = page(true);
    const { self, fire } = startWorker([mail, behind, front]);
    const { close, event } = tapped('/c/42');
    await fire('notificationclick', event);
    expect(close).toHaveBeenCalledOnce();
    expect(front.postMessage).toHaveBeenCalledExactlyOnceWith({ type: 'aura:open', path: '/c/42' });
    expect(front.focus).toHaveBeenCalledOnce();
    expect(behind.postMessage).not.toHaveBeenCalled();
    expect(mail.postMessage).not.toHaveBeenCalled();
    expect(self.clients.openWindow).not.toHaveBeenCalled();
  });

  // main.tsx lists the routes; the ones that draw the cockpit are the ones that listen.
  it.each(
    [
      ...readFileSync('src/main.tsx', 'utf8').matchAll(/\{ path: '(\/[^']*)', element: (.*) \}/g),
    ].map(
      ([, path = '', element]) =>
        [path.replace(/:\w+/, '42').replace('*', 'x/y'), element === 'cockpit'] as const,
    ),
  )('brings %s forward only if it is the cockpit: %s', async (path, isCockpit) => {
    const open = page(true, 'top-level', path);
    const { self, fire } = startWorker([open]);
    await fire('notificationclick', tapped('/c/7').event);
    expect(open.focus).toHaveBeenCalledTimes(isCockpit ? 1 : 0);
    expect(open.postMessage).toHaveBeenCalledTimes(isCockpit ? 1 : 0);
    expect(self.clients.openWindow).toHaveBeenCalledTimes(isCockpit ? 0 : 1);
  });

  it.each([
    '/api/files/fattura.pdf',
    '/MailClient/',
    '/apps/writer/',
    '/documentsx',
    '/mailbox',
    '/cx',
    '/nowhere',
  ])('does not take a tab on %s for the cockpit', async (path) => {
    const { self, fire } = startWorker([page(true, 'top-level', path)]);
    await fire('notificationclick', tapped('/c/7').event);
    expect(self.clients.openWindow).toHaveBeenCalledExactlyOnceWith('/c/7');
  });

  it('opens a cockpit when none is', async () => {
    const { self, fire } = startWorker([page(false, 'nested')]);
    await fire('notificationclick', tapped('/c/42').event);
    expect(self.clients.openWindow).toHaveBeenCalledExactlyOnceWith('/c/42');
  });

  it('subscribes again with the same key when the browser ended the subscription', async () => {
    const key = new ArrayBuffer(65);
    const oldSubscription = { options: { applicationServerKey: key } };
    const { self, fire } = startWorker();
    await fire('pushsubscriptionchange', { oldSubscription, newSubscription: null });
    expect(self.registration.pushManager.subscribe).toHaveBeenCalledExactlyOnceWith({
      userVisibleOnly: true,
      applicationServerKey: key,
    });
    // Already renewed by the browser, or with nothing to say what the key was.
    expect(await fire('pushsubscriptionchange', { oldSubscription, newSubscription: {} })).toBe(0);
    expect(await fire('pushsubscriptionchange', { oldSubscription: null })).toBe(0);
  });

  it('answers no request, so a stream never depends on it', () => {
    expect([...startWorker().listeners.keys()].sort()).toEqual([
      'notificationclick',
      'push',
      'pushsubscriptionchange',
    ]);
  });
});
