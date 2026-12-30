import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { jsonResponse, messagesSnapshotResponse, renderChat } from './chatTestHarness';

// A message's actions are pictures, each with its words for a screen reader and on hover.

afterEach(() => {
  vi.unstubAllGlobals();
});

async function answer(content = 'Eccomi.', shown: string | RegExp = 'Eccomi.', asked = 'ciao') {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        url.startsWith('/threads/')
          ? messagesSnapshotResponse([
              { id: 'msg-1', role: 'user', content: asked },
              { id: 'msg-2', role: 'assistant', content },
            ])
          : jsonResponse([]),
      ),
    ),
  );
  renderChat(<ExternalStoreChat threadId="conv-1" />);
  await screen.findByText(shown);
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

  const LINE = '«```sh` **x** <b>y</b>»: ha scritto Ada.\n\nRispondi «no».';
  const CODE = '```sh\nls\n```';
  it.each([
    ['the words of a quoted block', `\`\`\`\`quoted\n${LINE}\n\`\`\`\``, LINE],
    [
      'what is around it as it is',
      `**Ecco**\n\n\`\`\`\`quoted\n${LINE}\n\`\`\`\`\n\n${CODE}`,
      `**Ecco**\n\n${LINE}\n\n${CODE}`,
    ],
    [
      'code that shows one',
      '````md\n```quoted\nha scritto\n```\n````',
      '````md\n```quoted\nha scritto\n```\n````',
    ],
  ])('Copy takes %s', async (_, content, copied) => {
    const writeText = vi.fn(() => Promise.resolve());
    vi.stubGlobal('navigator', { clipboard: { writeText } });
    const rows = await answer(content, /ha scritto/);
    const last = rows.at(-1);
    if (last === undefined) throw new Error('no actions');
    fireEvent.click(within(last).getByRole('button', { name: 'Copy' }));
    expect(writeText).toHaveBeenCalledExactlyOnceWith(copied);
  });

  it('Copy leaves the person’s own words alone', async () => {
    const writeText = vi.fn(() => Promise.resolve());
    vi.stubGlobal('navigator', { clipboard: { writeText } });
    const own = '```quoted\nmio\n```';
    const [mine] = await answer('Eccomi.', 'Eccomi.', own);
    if (mine === undefined) throw new Error('no actions');
    fireEvent.click(within(mine).getByRole('button', { name: 'Copy' }));
    expect(writeText).toHaveBeenCalledExactlyOnceWith(own);
  });
});
