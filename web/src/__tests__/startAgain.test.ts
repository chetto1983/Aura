import { readFileSync } from 'node:fs';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

// The script that index.html runs before anything else, as the page holds it.
const page = new DOMParser().parseFromString(readFileSync('index.html', 'utf8'), 'text/html');
const source = page.getElementById('start-again')?.textContent ?? '';

const heard: [EventTarget, string, EventListenerOrEventListenerObject][] = [];
const reload = vi.fn();
const ask = vi.fn<(url: string, init?: RequestInit) => Promise<{ ok: boolean }>>();

function start({
  storage = sessionStorage,
  worker = false,
}: { storage?: Storage | null; worker?: boolean } = {}) {
  const listen = (type: string, listener: EventListenerOrEventListenerObject) => {
    heard.push([window, type, listener]);
    window.addEventListener(type, listener, true);
  };
  // The script's own listeners on the document are taken off after each test too.
  const onDocument = document.addEventListener.bind(document);
  const spy = vi
    .spyOn(document, 'addEventListener')
    .mockImplementation((type: string, listener: EventListenerOrEventListenerObject) => {
      heard.push([document, type, listener]);
      onDocument(type, listener, true);
    });
  const browser = { language: 'en', serviceWorker: { controller: worker ? {} : null } };
  // eslint-disable-next-line @typescript-eslint/no-implied-eval, @typescript-eslint/no-unsafe-call -- it is the page's own script
  new Function('addEventListener', 'location', 'sessionStorage', 'fetch', 'navigator', source)(
    listen,
    { reload },
    storage,
    ask,
    browser,
  );
  spy.mockRestore();
}

function fire(event: 'error' | 'load', type = 'module') {
  const script = document.createElement('script');
  script.type = type;
  document.head.append(script);
  script.dispatchEvent(new Event(event));
  script.remove();
}

const pass = (seconds: number) => vi.advanceTimersByTimeAsync(seconds * 1000);
const words = () => document.querySelector('[role=alert]')?.textContent;
const OPENING = 'Sto riaprendo Aura…Riprova';
const SAID = 'Aura non si è aperta. Controlla la connessione.Riprova';

beforeEach(() => {
  vi.useFakeTimers();
  reload.mockReset();
  ask.mockReset().mockResolvedValue({ ok: true });
  sessionStorage.clear();
  localStorage.setItem('aura.language', 'it');
  document.body.innerHTML = '<div id="root"></div>';
});

afterEach(() => {
  for (const [target, type, listener] of heard.splice(0))
    target.removeEventListener(type, listener, true);
  localStorage.clear();
  vi.useRealTimers();
});

it('opens the page again when a first file did not arrive, a little later each time', async () => {
  start();
  for (const seconds of [1, 2, 3]) {
    fire('error');
    await vi.advanceTimersByTimeAsync(seconds * 1000 - 1);
    expect(reload).toHaveBeenCalledTimes(seconds - 1);
    await vi.advanceTimersByTimeAsync(1);
    expect(reload).toHaveBeenCalledTimes(seconds);
  }
  expect(words()).toBe(OPENING);
});

it('says so with a button after three times, however long each took to fail', async () => {
  start();
  for (let i = 0; i < 4; i += 1) {
    fire('error');
    await pass(61);
  }
  expect(reload).toHaveBeenCalledTimes(3);
  expect(words()).toBe(SAID);
  document.querySelector('button')?.click();
  expect(reload).toHaveBeenCalledTimes(4);
});

it('says it is opening again at once, with the button, before Aura answers', () => {
  ask.mockReturnValue(new Promise(() => undefined));
  start();
  fire('error');
  expect(ask).not.toHaveBeenCalled();
  expect(words()).toBe(OPENING);
  document.querySelector('button')?.click();
  expect(reload).toHaveBeenCalledTimes(1);
});

it('changes the words in the same box when it gives up', async () => {
  ask.mockResolvedValue({ ok: false });
  start();
  fire('error');
  const box = document.querySelector('[role=alert]');
  await pass(600);
  expect([...document.querySelectorAll('[role=alert]')]).toEqual([box]);
  expect(document.querySelectorAll('button')).toHaveLength(1);
  expect(words()).toBe(SAID);
});

it('gives a page that did start its three tries again', async () => {
  start();
  for (let i = 0; i < 3; i += 1) {
    fire('error');
    await pass(5);
  }
  fire('load', 'text/javascript');
  expect(sessionStorage.getItem('aura.start.tries')).toBe('3');
  fire('load');
  for (let i = 0; i < 3; i += 1) {
    fire('error');
    await pass(5);
  }
  expect(reload).toHaveBeenCalledTimes(6);
  expect(words()).toBe(OPENING);
});

it('waits for Aura to answer before it reloads, asking as a page does', async () => {
  ask.mockResolvedValueOnce({ ok: false }).mockResolvedValueOnce({ ok: false });
  start();
  fire('error');
  await pass(1);
  expect(ask).toHaveBeenCalledWith('/', { cache: 'no-store', headers: { Accept: 'text/html' } });
  await pass(3);
  expect(reload).not.toHaveBeenCalled();
  await pass(3);
  expect(reload).toHaveBeenCalledTimes(1);
  expect(sessionStorage.getItem('aura.start.tries')).toBe('1');
});

it('stops asking after a while, and says so', async () => {
  ask.mockResolvedValue({ ok: false });
  start();
  fire('error');
  await pass(600);
  expect(ask).toHaveBeenCalledTimes(20);
  expect(reload).not.toHaveBeenCalled();
  expect(words()).toBe(SAID);
});

it('does not wait for ever on a request that never answers', async () => {
  ask.mockReturnValue(new Promise(() => undefined));
  start();
  fire('error');
  await pass(600);
  expect(ask).toHaveBeenCalledTimes(20);
  expect(reload).not.toHaveBeenCalled();
  expect(words()).toBe(SAID);
});

it('offline reloads where the service worker holds the page', async () => {
  ask.mockRejectedValue(new TypeError('Failed to fetch'));
  start({ worker: true });
  fire('error');
  await pass(1);
  expect(reload).toHaveBeenCalledTimes(1);
});

it('offline with no service worker keeps the page and asks again', async () => {
  ask.mockRejectedValueOnce(new TypeError('Failed to fetch'));
  start();
  fire('error');
  await pass(1);
  expect(reload).not.toHaveBeenCalled();
  await pass(3);
  expect(reload).toHaveBeenCalledTimes(1);
});

it('never reloads by itself where it cannot count, and speaks English', async () => {
  localStorage.setItem('aura.language', 'en');
  start({ storage: null });
  fire('load');
  fire('error');
  await pass(10);
  expect(reload).not.toHaveBeenCalled();
  expect(words()).toContain('Aura did not open.');
});

it('leaves an error of the page, or of another script, alone', async () => {
  start();
  window.dispatchEvent(new ErrorEvent('error', { message: 'x' }));
  fire('error', 'text/javascript');
  await pass(10);
  expect(reload).not.toHaveBeenCalled();
  expect(document.body.textContent).toBe('');
});
