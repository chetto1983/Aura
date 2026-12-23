import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import {
  focusManager,
  onlineManager,
  QueryClient,
  QueryClientProvider,
} from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import i18n from '../../i18n/i18n';
import { useCapabilities } from '../../admin/useAdmin';
import { PasswordChangeGate } from '../PasswordChangeGate';

const originalLocation = window.location;

function stubMe(passwordChangeRequired: boolean) {
  const calls: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      calls.push(`${(init?.method ?? 'GET').toUpperCase()} ${url}`);
      if (url === '/api/me') {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              identity_id: 'ada',
              capabilities: [],
              totp_enabled: false,
              password_change_required: passwordChangeRequired,
            }),
            { status: 200 },
          ),
        );
      }
      return Promise.resolve(new Response(null, { status: 204 }));
    }),
  );
  return calls;
}

function renderGate() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <PasswordChangeGate>
          <p>the cockpit</p>
        </PasswordChangeGate>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const tr = (key: string) => i18n.t(`settings.security.password.${key}`);

describe('PasswordChangeGate', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en');
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
    Object.defineProperty(window, 'location', { configurable: true, value: originalLocation });
  });

  it('renders only the change form while the password must change', async () => {
    stubMe(true);
    renderGate();
    expect(await screen.findByRole('heading', { name: tr('requiredTitle') })).toBeTruthy();
    expect(screen.getByRole('form', { name: tr('title') })).toBeTruthy();
    expect(screen.queryByText('the cockpit')).toBeNull();
  });

  it('renders the cockpit when the password is the person’s own', async () => {
    stubMe(false);
    renderGate();
    expect(await screen.findByText('the cockpit')).toBeTruthy();
    expect(screen.queryByRole('form', { name: tr('title') })).toBeNull();
  });

  it('shows neither while /api/me is still loading', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise<Response>(() => undefined)),
    );
    renderGate();
    expect(screen.queryByText('the cockpit')).toBeNull();
    expect(screen.queryByRole('form', { name: tr('title') })).toBeNull();
  });

  describe('while /api/me does not answer', () => {
    const UNANSWERED = 'Aura is not answering. Trying again shortly.';

    /** `/api/me` answers what `answer` says at each request, and counts them. */
    function stubAura(answer: () => Response | 'down') {
      const me = { requests: 0 };
      vi.stubGlobal(
        'fetch',
        vi.fn(() => {
          me.requests += 1;
          const response = answer();
          return response === 'down'
            ? Promise.reject(new TypeError('Failed to fetch'))
            : Promise.resolve(response);
        }),
      );
      return me;
    }

    const bad = () => new Response('bad gateway', { status: 502 });
    const good = () =>
      new Response(JSON.stringify({ identity_id: 'ada', capabilities: [] }), { status: 200 });

    const elapse = (ms: number) =>
      act(async () => {
        await vi.advanceTimersByTimeAsync(ms);
      });

    function Sibling() {
      useCapabilities();
      return null;
    }

    function mountGate(sibling = false) {
      const client = new QueryClient();
      const tree = (other: boolean) => (
        <QueryClientProvider client={client}>
          {other ? <Sibling /> : null}
          <PasswordChangeGate>
            <input aria-label="draft" />
          </PasswordChangeGate>
        </QueryClientProvider>
      );
      const view = render(tree(sibling));
      return {
        client,
        addSibling: () => {
          view.rerender(tree(true));
        },
      };
    }

    beforeEach(() => {
      vi.useFakeTimers();
    });

    afterEach(() => {
      focusManager.setFocused(undefined);
      onlineManager.setOnline(true);
    });

    it.each([
      ['a 502', bad],
      ['a 403', () => new Response('forbidden', { status: 403 })],
      ['a body that is not JSON', () => new Response('<html>', { status: 200 })],
      ['no connection', () => 'down' as const],
    ])('keeps the cockpit unmounted and says so after %s', async (_what, answer) => {
      const me = stubAura(answer);
      mountGate();
      await elapse(0);
      expect(screen.getByRole('status').textContent).toBe(UNANSWERED);
      expect(screen.queryByRole('textbox', { name: 'draft' })).toBeNull();
      expect(me.requests).toBe(1);
    });

    it('asks once every five seconds, whatever else reads who the caller is', async () => {
      const me = stubAura(bad);
      const gate = mountGate();
      await elapse(0);
      gate.addSibling();
      await elapse(4_999);
      expect(me.requests).toBe(1);
      await elapse(1);
      expect(me.requests).toBe(2);
      await elapse(10_000);
      expect(me.requests).toBe(4);
    });

    it('keeps the same page in place while it asks again', async () => {
      let answer: () => void = () => undefined;
      vi.stubGlobal(
        'fetch',
        vi.fn(
          () =>
            new Promise<Response>((resolve) => {
              answer = () => {
                resolve(bad());
              };
            }),
        ),
      );
      mountGate();
      answer();
      await elapse(0);
      const page = screen.getByRole('status');
      await elapse(5_000);
      expect(screen.getByRole('status')).toBe(page);
      expect(page.textContent).toBe(UNANSWERED);
    });

    it('asks at once from its button, and opens the cockpit when Aura answers', async () => {
      let up = false;
      const me = stubAura(() => (up ? good() : bad()));
      mountGate();
      await elapse(0);
      up = true;
      fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
      await elapse(0);
      expect(screen.getByRole('textbox', { name: 'draft' })).toBeTruthy();
      expect(me.requests).toBe(2);
      await elapse(20_000);
      expect(me.requests).toBe(2);
    });

    it('shows its button busy while its own request is out, and not on the automatic ones', async () => {
      let hold = false;
      let release: () => void = () => undefined;
      let requests = 0;
      vi.stubGlobal(
        'fetch',
        vi.fn(() => {
          requests += 1;
          if (!hold) return Promise.resolve(bad());
          return new Promise<Response>((resolve) => {
            release = () => {
              resolve(bad());
            };
          });
        }),
      );
      mountGate();
      await elapse(0);
      const button = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Retry' });

      hold = true;
      await elapse(5_000);
      expect(requests).toBe(2);
      expect(button().disabled).toBe(false);
      release();
      await elapse(0);

      fireEvent.click(button());
      await elapse(0);
      expect(requests).toBe(3);
      expect(button().disabled).toBe(true);
      release();
      await elapse(0);
      expect(button().disabled).toBe(false);
    });

    it('leaves its button usable while the browser is offline and no request is out', async () => {
      const me = stubAura(bad);
      mountGate();
      await elapse(0);
      onlineManager.setOnline(false);
      fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
      await elapse(0);
      expect(me.requests).toBe(1);
      expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Retry' }).disabled).toBe(false);
    });

    it('says Aura does not answer when the browser is offline from the start', async () => {
      const me = stubAura(good);
      onlineManager.setOnline(false);
      mountGate();
      await elapse(0);
      expect(screen.getByRole('status').textContent).toBe(UNANSWERED);
      expect(me.requests).toBe(0);
      await act(async () => {
        onlineManager.setOnline(true);
        await vi.advanceTimersByTimeAsync(0);
      });
      expect(screen.getByRole('textbox', { name: 'draft' })).toBeTruthy();
    });

    it('keeps the skeleton while an ended session leaves for sign-in, and asks no more', async () => {
      const me = stubAura(
        () =>
          new Response('unauthorized', {
            status: 401,
            headers: { 'WWW-Authenticate': 'Session' },
          }),
      );
      mountGate();
      await elapse(0);
      await elapse(20_000);
      expect(screen.getByRole('status').textContent).not.toBe(UNANSWERED);
      expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull();
      expect(screen.queryByRole('textbox', { name: 'draft' })).toBeNull();
      expect(me.requests).toBe(1);
    });

    it('does not ask while the page is hidden', async () => {
      const me = stubAura(bad);
      mountGate();
      await elapse(0);
      focusManager.setFocused(false);
      await elapse(20_000);
      expect(me.requests).toBe(1);
    });

    it('leaves the cockpit and a draft alone when a later read fails', async () => {
      let up = true;
      const me = stubAura(() => (up ? good() : bad()));
      const { client } = mountGate();
      await elapse(0);
      const draft = screen.getByRole<HTMLInputElement>('textbox', { name: 'draft' });
      fireEvent.change(draft, { target: { value: 'half a sentence' } });
      up = false;
      await act(() => client.invalidateQueries({ queryKey: ['me'] }));
      expect(me.requests).toBe(2);
      expect(screen.getByRole('textbox', { name: 'draft' })).toBe(draft);
      expect(draft.value).toBe('half a sentence');
      await elapse(20_000);
      expect(me.requests).toBe(2);
    });
  });

  it('reloads the sign-in page after the change', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const assign = vi.fn();
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: {
        origin: originalLocation.origin,
        href: `${originalLocation.origin}/`,
        pathname: '/',
        search: '',
        assign,
      },
    });
    const calls = stubMe(true);
    renderGate();
    fireEvent.change(await screen.findByLabelText(tr('currentLabel')), {
      target: { value: 'admin-set-Secret1' },
    });
    fireEvent.change(screen.getByLabelText(tr('newLabel')), {
      target: { value: 'chosen-by-me-Secret2' },
    });
    fireEvent.change(screen.getByLabelText(tr('confirmLabel')), {
      target: { value: 'chosen-by-me-Secret2' },
    });
    fireEvent.submit(screen.getByRole('form', { name: tr('title') }));
    await screen.findByRole('status');
    // The async advance lets the passive effect that arms the notice timer run first: the notice
    // arrived from a fetch resolved outside act.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3000);
    });
    expect(assign).toHaveBeenCalledWith('/login?password_changed=1');
    expect(calls).toContain('POST /api/me/password');
  });
});
