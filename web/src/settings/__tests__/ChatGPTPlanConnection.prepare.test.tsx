import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import '../../i18n/i18n';
import { ChatGPTPlanConnection } from '../ChatGPTPlanConnection';
import { json, pressLogin, showTab, signInPopup } from './chatgptSignInFixture';

const authURL = '/browser/chatgpt-0123456789abcdef01234567';
const PREPARE = '/api/settings/chatgpt/login/prepare';

/** The server, and what the page asked of it about a prepared browser, in order. */
function server(options: { connected?: boolean; prepare?: () => Promise<Response> } = {}) {
  const asked: string[] = [];
  const requests: RequestInit[] = [];
  let failStart = false;
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      if (input === PREPARE) {
        asked.push(init?.method === 'POST' ? 'prepare' : 'leave');
        requests.push(init ?? {});
        if (init?.method === 'POST' && options.prepare !== undefined) return options.prepare();
        return Promise.resolve(new Response(null, { status: 204 }));
      }
      if (init?.method === 'POST')
        return Promise.resolve(
          failStart
            ? json({ error: 'Unable to start ChatGPT sign-in' }, 502)
            : json({ auth_url: authURL, status: 'authorization_required' }),
        );
      if (init?.method === 'DELETE') return Promise.resolve(json({ cancelled: true }));
      const connected = options.connected === true;
      return Promise.resolve(
        json({
          connected,
          plan_enabled: connected,
          email: '',
          status: connected ? 'approved' : 'disconnected',
        }),
      );
    }),
  );
  return {
    asked,
    requests,
    failStarts: () => {
      failStart = true;
    },
  };
}

const settle = () => act(() => new Promise<void>((resolve) => setTimeout(resolve, 60)));

async function shown() {
  await waitFor(() => {
    expect(
      screen.queryByRole('button', { name: /Continue with ChatGPT|Disconnect ChatGPT/ }),
    ).not.toBeNull();
  });
  await settle();
}

function change(state: 'visible' | 'hidden') {
  showTab(state);
  fireEvent(document, new Event('visibilitychange'));
}

beforeEach(() => {
  showTab('visible');
  vi.spyOn(window, 'open').mockReturnValue(signInPopup() as unknown as Window);
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('preparing the ChatGPT sign-in', () => {
  it('asks once while the button is on the page, and leaves once with it', async () => {
    const { asked, requests } = server();
    const view = render(
      <StrictMode>
        <ChatGPTPlanConnection />
      </StrictMode>,
    );
    await shown();
    fireEvent(window, new Event('focus'));
    await settle();
    expect(asked).toEqual(['prepare']);
    expect(requests[0]?.credentials).toBe('same-origin');
    view.unmount();
    await settle();
    expect(asked).toEqual(['prepare', 'leave']);
    expect(requests[1]?.keepalive).toBe(true);
  });

  it('does not ask for an account that is connected', async () => {
    const { asked } = server({ connected: true });
    const view = render(<ChatGPTPlanConnection />);
    await shown();
    view.unmount();
    await settle();
    expect(asked).toEqual([]);
  });

  it('waits for a hidden tab to be looked at', async () => {
    showTab('hidden');
    const { asked } = server();
    render(<ChatGPTPlanConnection />);
    await shown();
    expect(asked).toEqual([]);
    change('visible');
    await settle();
    expect(asked).toEqual(['prepare']);
    change('hidden');
    change('visible');
    await settle();
    expect(asked).toEqual(['prepare', 'prepare']);
  });

  it('leaves when the tab closes or goes elsewhere', async () => {
    const { asked } = server();
    render(<ChatGPTPlanConnection />);
    await shown();
    fireEvent(window, new Event('pagehide'));
    await settle();
    expect(asked).toEqual(['prepare', 'leave']);
  });

  it('gives the prepared browser to the press, and prepares another after a cancellation', async () => {
    const { asked } = server();
    const view = render(<ChatGPTPlanConnection />);
    await shown();
    await pressLogin();
    await screen.findByRole('link', { name: 'Open ChatGPT sign-in' });
    expect(asked).toEqual(['prepare']);
    fireEvent.click(screen.getByRole('button', { name: 'Cancel sign-in' }));
    await screen.findByText('Sign-in cancelled. Continue with ChatGPT to try again.');
    await settle();
    expect(asked).toEqual(['prepare', 'prepare']);
    await pressLogin();
    await screen.findByRole('link', { name: 'Open ChatGPT sign-in' });
    view.unmount();
    await settle();
    expect(asked).toEqual(['prepare', 'prepare']);
  });

  it('asks once more after a start that failed, and never in a loop', async () => {
    const { asked, failStarts } = server({
      prepare: () => Promise.resolve(json({ error: 'Unable to prepare ChatGPT sign-in' }, 502)),
    });
    failStarts();
    render(<ChatGPTPlanConnection />);
    await shown();
    expect(asked).toEqual(['prepare']);
    expect(screen.queryByRole('alert')).toBeNull();
    await pressLogin();
    await screen.findByRole('alert');
    await settle();
    await settle();
    expect(asked).toEqual(['prepare', 'prepare']);
  });

  it('lets no leave overtake the prepare it answers', async () => {
    let answer: (response: Response) => void = () => undefined;
    const { asked } = server({
      prepare: () =>
        new Promise<Response>((resolve) => {
          answer = resolve;
        }),
    });
    const view = render(<ChatGPTPlanConnection />);
    await shown();
    view.unmount();
    await settle();
    expect(asked).toEqual(['prepare']);
    answer(new Response(null, { status: 204 }));
    await settle();
    expect(asked).toEqual(['prepare', 'leave']);
  });
});
