import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import '../../i18n/i18n';
import { gated, renderCard, stubResolve, type ResolveCall } from './approvalCardHarness';

// Who makes the conversation go on is settled before the answer leaves: the thread, or the server
// when the thread says that it will not.

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('an answer nobody here goes on from', () => {
  it.each([
    { taken: false, name: 'Decline', body: { action: 'decline', continue: true } },
    {
      taken: false,
      name: 'Approve once',
      body: {
        action: 'accept',
        content: 'gateway_scope:once:mail__send_message',
        continue: true,
      },
    },
    { taken: true, name: 'Decline', body: { action: 'decline' } },
    { taken: undefined, name: 'Decline', body: { action: 'decline' } },
  ])('$name, taken by the thread: $taken', async ({ taken, name, body }) => {
    const calls: ResolveCall[] = [];
    vi.stubGlobal('fetch', stubResolve(calls));
    renderCard({ approval: gated('t', 'to: anna'), onResolutionStarted: () => taken });
    fireEvent.click(screen.getByRole('button', { name }));
    await waitFor(() => {
      expect(calls).toHaveLength(1);
    });
    expect(calls[0]?.body).toEqual(body);
  });
});
