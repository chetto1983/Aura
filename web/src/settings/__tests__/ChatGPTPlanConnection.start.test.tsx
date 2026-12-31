import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import { ChatGPTPlanConnection } from '../ChatGPTPlanConnection';
import { json, pressLogin, showTab, signInPopup } from './chatgptSignInFixture';

const firstURL = '/browser/chatgpt-0123456789abcdef01234567';
const secondURL = '/browser/chatgpt-abcdef0123456789abcdef01';

/** A server whose start answers when the test says so. */
function server(status: Record<string, string> = {}) {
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
        json({
          connected: false,
          plan_enabled: false,
          email: '',
          status: 'disconnected',
          ...status,
        }),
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
      "I couldn't open ChatGPT. Try again.",
    );
    expect(popup.close).toHaveBeenCalled();
    const retried = signInPopup();
    popups(retried);
    await pressLogin();
    await opens(1, secondURL);
    expect(retried.location.href).toBe(`${window.location.origin}${secondURL}`);
    expect(starts).toHaveLength(2);
  });

  it.each([
    [
      'open_failed',
      "I couldn't open ChatGPT. Try again.",
      'Non sono riuscita ad aprire ChatGPT. Riprova.',
    ],
    [
      'browser_busy',
      'I have no free browser right now. Try again in a few minutes.',
      'In questo momento non ho un navigatore libero. Riprova tra qualche minuto.',
    ],
    [
      'start_timeout',
      'ChatGPT is taking too long to open. Try again.',
      'ChatGPT ci mette troppo ad aprirsi. Riprova.',
    ],
  ])('says a failed start (%s) in the words of the page, and keeps them', async (code, en, ita) => {
    popups(signInPopup());
    const status = { status: 'disconnected' };
    const { answer } = server(status);
    render(<ChatGPTPlanConnection />);
    await pressLogin();
    Object.assign(status, { status: 'error', code, error: 'chatgpt plan: server words' });
    await answer(0, json({ error: 'Unable to start ChatGPT sign-in' }, 502));
    await waitFor(() => {
      expect(screen.getByRole('alert').textContent).toBe(en);
    });
    fireEvent(window, new Event('focus'));
    await pause(50);
    expect(screen.getByRole('alert').textContent).toBe(en);
    await act(() => i18n.changeLanguage('it'));
    expect(screen.getByRole('alert').textContent).toBe(ita);
    await act(() => i18n.changeLanguage('en'));
  });

  it('replaces a window left over from before the page was reloaded', async () => {
    const leftover = signInPopup();
    leftover.document.body.append(leftover.document.createElement('p'));
    const fresh = signInPopup();
    popups(leftover, fresh);
    const { opens } = server();
    render(<ChatGPTPlanConnection />);
    await pressLogin();
    expect(leftover.close).toHaveBeenCalled();
    expect(fresh.document.body.textContent).toBe('Opening ChatGPT…');
    await opens(0, firstURL);
    expect(fresh.location.href).toBe(`${window.location.origin}${firstURL}`);
    expect(leftover.location.href).toBe('');
  });

  it('comes to the front when the button is pressed again, before and after its page', async () => {
    const popup = signInPopup();
    const open = popups(popup, popup, popup);
    const { starts, cancelled, opens } = server();
    render(<ChatGPTPlanConnection />);
    await pressLogin();
    await pressLogin();
    // By name: Chromium ignores focus() from a page that is not the window's opener.
    expect(open.mock.calls.slice(1)).toEqual([['', 'aura-chatgpt-login']]);
    await opens(0, firstURL);
    popup.opener = window;
    await pressLogin();
    expect(open.mock.calls.slice(2)).toEqual([['', 'aura-chatgpt-login']]);
    expect(popup.opener).toBeNull();
    expect(popup.location.href).toBe(`${window.location.origin}${firstURL}`);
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
