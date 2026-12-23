import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import '../../i18n/i18n';
import { closePushBrowser, openPushBrowser, servePush } from '../../test/pushBrowser';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { approvalsFetch, renderChat, row } from './approvalChatHarness';

const QUESTION = 'Should I tell you even when Aura is closed?';

/** The chat's scripted server, with the push routes beside it. */
function serve() {
  servePush();
  const push = globalThis.fetch;
  const chat = approvalsFetch([row('t-1', 'Send it?')], []) as unknown as typeof fetch;
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) =>
    typeof input === 'string' && input.startsWith('/api/push/')
      ? push(input, init)
      : chat(input, init),
  );
}

beforeEach(() => {
  localStorage.clear();
});

afterEach(() => {
  closePushBrowser();
});

describe('ExternalStoreChat and the notifications offer', () => {
  it('offers them once the card that waited is answered', async () => {
    openPushBrowser();
    serve();
    renderChat(<ExternalStoreChat threadId="c-1" />);
    await screen.findByText('Send it?');
    expect(screen.queryByText(QUESTION)).toBeNull();
    fireEvent.click(await screen.findByRole('option', { name: 'Yes' }));
    fireEvent.click(screen.getByRole('button', { name: 'Answer' }));
    expect(await screen.findByText(QUESTION)).toBeInTheDocument();
    const later = screen.getByRole('button', { name: 'Not now' });
    later.focus();
    fireEvent.click(later);
    expect(document.activeElement).toBe(screen.getByPlaceholderText('Ask Aura'));
  });
});
