import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen, waitFor } from '@testing-library/react';
import '../../i18n/i18n';
import { ChatGPTPlanConnection } from '../ChatGPTPlanConnection';
import { json, pressLogin, showTab, signInPopup } from './chatgptSignInFixture';

const firstURL = '/browser/chatgpt-0123456789abcdef01234567';
const secondURL = '/browser/chatgpt-abcdef0123456789abcdef01';

/** A server whose start answers when the test says so. */
function server() {
  const starts: ((response: Response) => void)[] = [];
  const cancelled: unknown[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === 'POST')
        return new Promise<Response>((resolve) => {
          starts.push(resolve);
        });
      if (init?.method === 'DELETE') {
        cancelled.push(init.body);
        return Promise.resolve(json({ cancelled: true }));
      }
      return Promise.resolve(
        json({ connected: false, plan_enabled: false, email: '', status: 'disconnected' }),
      );
    }),
  );
  const answer = async (index: number, response: Response) => {
    await waitFor(() => {
      expect(starts.length).toBeGreaterThan(index);
    });
    await act(async () => {
      starts[index]?.(response);
      await Promise.resolve();
    });
  };
  const opens = (index: number, route: string) =>
    answer(index, json({ auth_url: route, status: 'authorization_required' }));
  return { starts, cancelled, answer, opens };
}

function popups(...windows: (ReturnType<typeof signInPopup> | null)[]) {
  const open = vi.spyOn(window, 'open');
  for (const popup of windows) open.mockReturnValueOnce(popup as unknown as Window | null);
  return open;
}

const pause = (ms: number) => act(() => new Promise<void>((resolve) => setTimeout(resolve, ms)));

beforeEach(() => {
  showTab('hidden');
});

afterEach(() => {
  document.body.removeAttribute('style');
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('the ChatGPT sign-in window', () => {
  it('says what it is doing at once, in the colours of the page', async () => {
    document.body.style.backgroundColor = 'rgb(16, 18, 20)';
    document.body.style.color = 'rgb(240, 240, 240)';
    const popup = signInPopup();
    popups(popup);
    const { opens } = server();
    render(<ChatGPTPlanConnection />);
    await pressLogin();
    expect(popup.document.title).toBe('Opening ChatGPT…');
    expect(popup.document.body.textContent).toBe('Opening ChatGPT…');
    expect(popup.document.body.style.backgroundColor).toBe('rgb(16, 18, 20)');
    expect(popup.document.body.style.color).toBe('rgb(240, 240, 240)');
    expect(popup.document.querySelector('meta[name=viewport]')).not.toBeNull();
    expect(popup.opener).toBeNull();
    await opens(0, firstURL);
    expect(popup.location.href).toBe(`${window.location.origin}${firstURL}`);
  });

  it('writes its words again when the browser replaces the blank page, and never over the next', async () => {
    const popup = signInPopup();
    popups(popup);
    const { opens } = server();
    render(<ChatGPTPlanConnection />);
    await pressLogin();
    popup.location.href = 'about:blank';
    popup.document = document.implementation.createHTMLDocument('');
    popup.dispatchEvent(new Event('load'));
    expect(popup.document.body.textContent).toBe('Opening ChatGPT…');
    await opens(0, firstURL);
    popup.document = document.implementation.createHTMLDocument('');
    popup.dispatchEvent(new Event('load'));
    expect(popup.document.body.textContent).toBe('');
  });

  it('closes when the start fails, and the page says why and offers the button', async () => {
    const popup = signInPopup();
    popups(popup);
    const { answer, opens, starts } = server();
    render(<ChatGPTPlanConnection />);
    await pressLogin();
    await answer(0, json({ error: 'Unable to start ChatGPT sign-in' }, 502));
    expect(await screen.findByRole('alert')).toHaveProperty(
      'textContent',
      'Unable to start ChatGPT sign-in',
    );
    expect(popup.close).toHaveBeenCalled();
    const retried = signInPopup();
    popups(retried);
    await pressLogin();
    await opens(1, secondURL);
    expect(retried.location.href).toBe(`${window.location.origin}${secondURL}`);
    expect(starts).toHaveLength(2);
  });

  it('comes to the front when the button is pressed again, before and after its page', async () => {
    const popup = signInPopup();
    const open = popups(popup);
    const { starts, cancelled, opens } = server();
    render(<ChatGPTPlanConnection />);
    await pressLogin();
    await pressLogin();
    expect(popup.focus).toHaveBeenCalledTimes(1);
    await opens(0, firstURL);
    await pressLogin();
    expect(popup.focus).toHaveBeenCalledTimes(2);
    expect(open).toHaveBeenCalledTimes(1);
    expect(starts).toHaveLength(1);
    expect(cancelled).toHaveLength(0);
  });

  it('opens again on the same attempt when it was closed while starting', async () => {
    const closed = signInPopup();
    const again = signInPopup();
    const open = popups(closed, again);
    const { starts, cancelled, opens } = server();
    render(<ChatGPTPlanConnection />);
    await pressLogin();
    closed.closed = true;
    await pause(1100);
    expect(screen.queryByText('Sign-in cancelled. Continue with ChatGPT to try again.')).toBeNull();
    await pressLogin();
    expect(open).toHaveBeenCalledTimes(2);
    expect(again.document.body.textContent).toBe('Opening ChatGPT…');
    await opens(0, firstURL);
    expect(again.location.href).toBe(`${window.location.origin}${firstURL}`);
    expect(starts).toHaveLength(1);
    expect(cancelled).toHaveLength(0);
  });

  it('starts over when it was closed after its page had come up', async () => {
    const closed = signInPopup();
    const fresh = signInPopup();
    popups(closed, fresh);
    const { cancelled, opens } = server();
    render(<ChatGPTPlanConnection />);
    await pressLogin();
    await opens(0, firstURL);
    closed.closed = true;
    await pressLogin();
    await opens(1, secondURL);
    await waitFor(() => {
      expect(fresh.location.href).toBe(`${window.location.origin}${secondURL}`);
    });
    expect(cancelled).toEqual([JSON.stringify({ auth_url: firstURL })]);
  });

  it('opens on the page already up when the browser had blocked it', async () => {
    const popup = signInPopup();
    popups(null, popup);
    const { starts, cancelled, opens } = server();
    render(<ChatGPTPlanConnection />);
    await pressLogin();
    await opens(0, firstURL);
    await screen.findByRole('link', { name: 'Open ChatGPT sign-in' });
    await pressLogin();
    expect(popup.location.href).toBe(`${window.location.origin}${firstURL}`);
    expect(starts).toHaveLength(1);
    expect(cancelled).toHaveLength(0);
  });
});
