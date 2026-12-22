import { describe, expect, it } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import {
  AssistantRuntimeProvider,
  MessagePrimitive,
  ThreadPrimitive,
  useExternalStoreRuntime,
  type ThreadMessageLike,
} from '@assistant-ui/react';
import '../../i18n/i18n'; // side-effect: initialise i18next so t() resolves keys
import { AnswerText } from '../AnswerText';

const user = (id: string): ThreadMessageLike => ({ id, role: 'user', content: 'q' });

/** A replayed turn's model call that searched: `titles` are the sources, numbered from 1. */
function search(id: string, titles: readonly string[]): ThreadMessageLike {
  const display = {
    type: 'web_result',
    tool_call_id: id,
    web_results: [],
    sources: titles.map((title, i) => ({
      ref_id: `src-${String(i + 1)}`,
      index: i + 1,
      title,
      url: `https://${title.toLowerCase()}.test/page`,
    })),
  };
  const part = { type: 'tool-call', toolCallId: id, toolName: 'web_search', args: {}, display };
  return { id: `m-${id}`, role: 'assistant', content: [part] } as unknown as ThreadMessageLike;
}

const answer = (id: string, text: string): ThreadMessageLike => ({
  id,
  role: 'assistant',
  content: [{ type: 'text', text }],
});

const parts = { Text: AnswerText, tools: { Fallback: () => null } };

function Thread({ turns }: { readonly turns: readonly ThreadMessageLike[] }) {
  const runtime = useExternalStoreRuntime({
    messages: turns,
    convertMessage: (message: ThreadMessageLike) => message,
    onNew: () => Promise.resolve(),
  });
  return (
    <AssistantRuntimeProvider runtime={runtime}>
      <ThreadPrimitive.Messages>
        {({ message }) =>
          message.role === 'assistant' ? <MessagePrimitive.Parts components={parts} /> : null
        }
      </ThreadPrimitive.Messages>
    </AssistantRuntimeProvider>
  );
}

describe('AnswerText', () => {
  it('makes a [n] of the answer the button of its own turn’s source', async () => {
    render(
      <Thread
        turns={[
          user('u1'),
          search('c1', ['Alpha', 'Beta']),
          answer('a1', 'First [2].'),
          user('u2'),
          search('c2', ['Gamma']),
          answer('a2', 'Second [1].'),
        ]}
      />,
    );
    expect(await screen.findByRole('button', { name: 'Source 2: Beta' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Source 1: Gamma' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Alpha/ })).toBeNull();
  });

  it('keeps as text a number with no source, and a number inside code', async () => {
    const text = 'Known [1], unknown [9], `arr[1]`.\n\n```\nlist[1]\n```';
    const { container } = render(
      <Thread turns={[user('u'), search('c', ['Alpha']), answer('a', text)]} />,
    );
    expect(await screen.findAllByRole('button', { name: /Source \d/ })).toHaveLength(1);
    expect(container.textContent).toContain('unknown [9]');
    expect(container.textContent).toContain('arr[1]');
    expect(container.textContent).toContain('list[1]');
  });

  it('keeps an open card open while the answer goes on', async () => {
    const before = [user('u'), search('c', ['Alpha'])];
    const { rerender } = render(<Thread turns={[...before, answer('a', 'So [1]')]} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Source 1: Alpha' }));
    expect(screen.getByRole('link', { name: 'Alpha' })).toBeTruthy();

    await act(async () => {
      rerender(<Thread turns={[...before, answer('a', 'So [1] it goes on.')]} />);
      await Promise.resolve();
    });
    expect(await screen.findByText(/it goes on/)).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Alpha' })).toBeTruthy();
  });
});
