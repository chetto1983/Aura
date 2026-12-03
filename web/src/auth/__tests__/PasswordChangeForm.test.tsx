import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import { PasswordChangeForm } from '../PasswordChangeForm';

// What a mocked fetch can prove: the form sends nothing until the new pair is valid, sends the
// passwords only in the body of POST /api/me/password, and reads the server's refusal codes.

const CURRENT = 'admin-set-Secret1';
const NEXT = 'chosen-by-me-Secret2';

interface Sent {
  readonly url: string;
  readonly method: string;
  readonly body: string;
}

function stubServer(status: number, body?: unknown) {
  const sent: Sent[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      sent.push({
        url: typeof input === 'string' ? input : input instanceof URL ? input.href : input.url,
        method: (init?.method ?? 'GET').toUpperCase(),
        body: typeof init?.body === 'string' ? init.body : '',
      });
      return Promise.resolve(
        new Response(body === undefined ? null : JSON.stringify(body), { status }),
      );
    }),
  );
  return sent;
}

const tr = (key: string, options: Record<string, unknown> = {}) =>
  i18n.t(`settings.security.password.${key}`, options);

function fill(current: string, next: string, confirm: string) {
  fireEvent.change(screen.getByLabelText(tr('currentLabel')), { target: { value: current } });
  fireEvent.change(screen.getByLabelText(tr('newLabel')), { target: { value: next } });
  fireEvent.change(screen.getByLabelText(tr('confirmLabel')), { target: { value: confirm } });
  fireEvent.submit(screen.getByRole('form', { name: tr('title') }));
}

function renderForm() {
  const onDone = vi.fn();
  render(<PasswordChangeForm onDone={onDone} />);
  return onDone;
}

describe('PasswordChangeForm', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en');
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it.each([
    ['a mismatched confirmation', CURRENT, NEXT, `${NEXT}x`, 'mismatch'],
    ['an empty new password', CURRENT, '', '', 'newRequired'],
    ['an empty current password', '', NEXT, NEXT, 'currentRequired'],
    ['a new password under the minimum', CURRENT, 'short', 'short', 'tooShort'],
  ])('sends nothing for %s and says why', (_, current, next, confirm, message) => {
    const sent = stubServer(204);
    renderForm();
    fill(current, next, confirm);
    expect(screen.getByRole('alert').textContent).toBe(tr(message, { min: 8 }));
    expect(sent).toHaveLength(0);
  });

  it('marks only the fields the error is about', () => {
    stubServer(204);
    renderForm();
    fill(CURRENT, NEXT, `${NEXT}x`);
    expect(screen.getByLabelText(tr('currentLabel')).getAttribute('aria-invalid')).toBeNull();
    expect(screen.getByLabelText(tr('newLabel')).getAttribute('aria-invalid')).toBe('true');
    expect(screen.getByLabelText(tr('confirmLabel')).getAttribute('aria-invalid')).toBe('true');
  });

  it('shows the wrong-current message on a 400 wrong_current_password', async () => {
    const sent = stubServer(400, { error: 'wrong_current_password' });
    const onDone = renderForm();
    fill('not-my-password', NEXT, NEXT);
    expect((await screen.findByRole('alert')).textContent).toBe(tr('wrongCurrent'));
    expect(screen.getByLabelText(tr('currentLabel')).getAttribute('aria-invalid')).toBe('true');
    expect(sent).toEqual([
      {
        url: '/api/me/password',
        method: 'POST',
        body: JSON.stringify({ current_password: 'not-my-password', new_password: NEXT }),
      },
    ]);
    expect(onDone).not.toHaveBeenCalled();
  });

  it.each([
    [400, { error: 'same_password' }, 'samePassword'],
    [503, { error: 'password_change_unavailable' }, 'failed'],
    [400, { error: 'invalid_request' }, 'failed'],
  ])('maps a %i %j to its message', async (status, body, message) => {
    stubServer(status, body);
    renderForm();
    fill(CURRENT, NEXT, NEXT);
    expect((await screen.findByRole('alert')).textContent).toBe(tr(message));
  });

  it('says the change went through, then goes to sign-in', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    await i18n.changeLanguage('it');
    stubServer(204);
    const onDone = renderForm();
    fill(CURRENT, NEXT, NEXT);
    expect((await screen.findByRole('status')).textContent).toBe(
      'Password cambiata: accedi di nuovo',
    );
    expect(screen.queryByLabelText(tr('currentLabel'))).toBeNull();
    expect(onDone).not.toHaveBeenCalled();
    // The async advance lets the passive effect that arms the notice timer run first: the notice
    // arrived from a fetch resolved outside act.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3000);
    });
    expect(onDone).toHaveBeenCalledTimes(1);
  });

  it('sends one request for a double submit', async () => {
    const sent = stubServer(204);
    renderForm();
    fill(CURRENT, NEXT, NEXT);
    fireEvent.submit(screen.getByRole('form', { name: tr('title') }));
    await screen.findByRole('status');
    expect(sent).toHaveLength(1);
  });
});
