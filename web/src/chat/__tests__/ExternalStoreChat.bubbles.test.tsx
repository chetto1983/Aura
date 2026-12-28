import { screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { jsonResponse, messagesSnapshotResponse, renderChat } from './chatTestHarness';

// Every chat looks like a talk (spec 2026-12-27, section 1.9): both speakers in bubbles, what
// needs the column's width outside them.

async function show(...answer: readonly Record<string, unknown>[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        url.startsWith('/threads/')
          ? messagesSnapshotResponse([{ id: 'msg-1', role: 'user', content: 'mine' }, ...answer])
          : jsonResponse([]),
      ),
    ),
  );
  renderChat(<ExternalStoreChat threadId="conv-1" />);
  await screen.findByText('mine');
}

const said = (content: string, more: Record<string, unknown> = {}) => ({
  id: 'msg-2',
  role: 'assistant',
  content,
  ...more,
});

const bubbleOf = (element: Element) => element.closest('.aura-bubble');
const bubbles = () => document.querySelectorAll('[data-message-role="assistant"] .aura-bubble');

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('the talk in bubbles', () => {
  it('draws the two speakers in one bubble each', async () => {
    await show(said('First words.\n\nMore words.\n\n- and a point'));
    const first = await screen.findByText('First words.');
    expect(bubbleOf(first)).not.toBeNull();
    expect(bubbleOf(screen.getByText('More words.'))).toBe(bubbleOf(first));
    expect(bubbleOf(screen.getByText('and a point'))).toBe(bubbleOf(first));
    expect(bubbles()).toHaveLength(1);
    expect(bubbleOf(screen.getByText('mine'))).not.toBeNull();
  });

  it('leaves tables, code and pictures at the width of the column', async () => {
    await show(
      said(
        [
          'Before.',
          '| Metric |\n| --- |\n| Latency |',
          'Between.',
          '```\nmake coffee\n```',
          '![a chart](https://example.test/chart.png)',
          'After.',
          '- a list\n\n  | In |\n  | --- |\n  | it |',
        ].join('\n\n'),
      ),
    );
    await screen.findByText('After.');
    expect(document.querySelectorAll('.aura-bubble table')).toHaveLength(0);
    expect(bubbleOf(screen.getByText('make coffee'))).toBeNull();
    expect(bubbleOf(screen.getByRole('img', { name: 'a chart' }))).toBeNull();
    expect(bubbleOf(screen.getByText('a list'))).toBeNull();
    expect(bubbles()).toHaveLength(3);
  });

  it('draws no bubble round a card, or round an answer that is only a table', async () => {
    await show(said('| Metric |\n| --- |\n| Latency |'));
    await screen.findByRole('table');
    expect(bubbles()).toHaveLength(0);
  });

  it('marks the last message, and one that ended with no answer', async () => {
    await show(said('x', { interrupted: 'stopped' }), {
      id: 'msg-3',
      role: 'assistant',
      content: 'Later.',
    });
    await screen.findByText('Later.');
    const [stopped, later] = document.querySelectorAll('[data-message-role="assistant"]');
    expect(stopped).toHaveAttribute('data-stopped');
    expect(stopped).not.toHaveAttribute('data-last');
    expect(later).toHaveAttribute('data-last');
    expect(later).not.toHaveAttribute('data-stopped');
  });

  it('lets a touch of a message take the focus, without a tab stop of its own', async () => {
    await show(said('Words.'));
    await screen.findByText('Words.');
    for (const message of document.querySelectorAll('[data-message-role]')) {
      expect(message).toHaveAttribute('tabindex', '-1');
    }
  });
});
