import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { jsonResponse, messagesSnapshotResponse, renderChat } from './chatTestHarness';

// A message's actions are pictures, each with its words for a screen reader and on hover.

afterEach(() => {
  vi.unstubAllGlobals();
});

async function answer() {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        url.startsWith('/threads/')
          ? messagesSnapshotResponse([
              { id: 'msg-1', role: 'user', content: 'ciao' },
              { id: 'msg-2', role: 'assistant', content: 'Eccomi.' },
            ])
          : jsonResponse([]),
      ),
    ),
  );
  renderChat(<ExternalStoreChat threadId="conv-1" />);
  await screen.findByText('Eccomi.');
  return [...document.querySelectorAll<HTMLElement>('[data-message-actions]')];
}

describe('the actions of a message', () => {
  it('show no words and are named for both speakers', async () => {
    const rows = await answer();
    const buttons = rows.flatMap((row) => within(row).getAllByRole('button'));
    expect(buttons.map((button) => button.getAttribute('aria-label'))).toEqual([
      'Edit',
      'Copy',
      'Copy',
      'Regenerate',
    ]);
    for (const button of buttons) {
      expect(button.textContent).toBe('');
      expect(button.title).toBe(button.getAttribute('aria-label'));
      expect(button.querySelector('svg')).not.toBeNull();
    }
  });

  it('Copy says it has copied, in the same place', async () => {
    vi.stubGlobal('navigator', { clipboard: { writeText: () => Promise.resolve() } });
    const [mine] = await answer();
    if (mine === undefined) throw new Error('no actions');
    const copy = within(mine).getByRole('button', { name: 'Copy' });
    fireEvent.click(copy);
    await waitFor(() => {
      expect(copy).toHaveAttribute('aria-label', 'Copied');
    });
  });
});
