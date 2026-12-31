import { readFileSync } from 'node:fs';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

// The script that index.html runs before anything else, as the page holds it.
const page = new DOMParser().parseFromString(readFileSync('index.html', 'utf8'), 'text/html');
const source = page.getElementById('start-again')?.textContent ?? '';

const heard: EventListenerOrEventListenerObject[] = [];
const reload = vi.fn();

function start(storage: Storage | null = sessionStorage) {
  const listen = (type: string, listener: EventListenerOrEventListenerObject) => {
    heard.push(listener);
    window.addEventListener(type, listener, true);
  };
  // eslint-disable-next-line @typescript-eslint/no-implied-eval, @typescript-eslint/no-unsafe-call -- it is the page's own script
  new Function('addEventListener', 'location', 'sessionStorage', source)(
    listen,
    { reload },
    storage,
  );
}

function fail(type: string) {
  const script = document.createElement('script');
  script.type = type;
  document.head.append(script);
  script.dispatchEvent(new Event('error'));
  script.remove();
}

beforeEach(() => {
  vi.useFakeTimers();
  reload.mockReset();
  sessionStorage.clear();
  localStorage.setItem('aura.language', 'it');
  document.body.innerHTML = '<div id="root"></div>';
});

afterEach(() => {
  for (const listener of heard.splice(0)) window.removeEventListener('error', listener, true);
  localStorage.clear();
  vi.useRealTimers();
});

it('opens the page again when a first file did not arrive, a little later each time', () => {
  start();
  for (const seconds of [1, 2, 3]) {
    fail('module');
    vi.advanceTimersByTime(seconds * 1000 - 1);
    expect(reload).toHaveBeenCalledTimes(seconds - 1);
    vi.advanceTimersByTime(1);
    expect(reload).toHaveBeenCalledTimes(seconds);
  }
  expect(document.body.textContent).toBe('');
});

it('says so with a button after three times, and starts counting again a minute later', () => {
  start();
  for (let i = 0; i < 4; i += 1) fail('module');
  vi.advanceTimersByTime(10_000);
  expect(reload).toHaveBeenCalledTimes(3);
  expect(document.querySelector('[role=alert]')?.textContent).toBe(
    'Aura non si è aperta. Controlla la connessione.Riprova',
  );
  document.querySelector('button')?.click();
  expect(reload).toHaveBeenCalledTimes(4);

  vi.advanceTimersByTime(60_000);
  fail('module');
  vi.advanceTimersByTime(1000);
  expect(reload).toHaveBeenCalledTimes(5);
});

it('never reloads by itself where it cannot count, and speaks English', () => {
  localStorage.setItem('aura.language', 'en');
  start(null);
  fail('module');
  vi.advanceTimersByTime(10_000);
  expect(reload).not.toHaveBeenCalled();
  expect(document.querySelector('[role=alert]')?.textContent).toContain('Aura did not open.');
});

it('leaves an error of the page, or of another script, alone', () => {
  start();
  window.dispatchEvent(new ErrorEvent('error', { message: 'x' }));
  fail('text/javascript');
  vi.advanceTimersByTime(10_000);
  expect(reload).not.toHaveBeenCalled();
  expect(document.body.textContent).toBe('');
});
