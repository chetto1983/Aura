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

  /** What the server sends for a followed mail's line (internal/agui/server_display_watch.go). */
  const quoted = (text: string) => answer('a', `\`\`\`\`quoted\n${text}\n\`\`\`\``);

  it.each([
    'Preventivo tetto',
    '**x** _y_ ~~z~~',
    '[a](http://b.test) <http://b.test>',
    'http://b.test www.b.test ada@example.net',
    '# x',
    '`x` ```y```',
    '<b>x</b> <img src=x onerror="alert(1)">',
    '![x](http://b.test/pixel.png)',
    '| a | b |',
    'x [1]',
  ])('says %s of a followed mail in the bubble, as plain text', async (subject) => {
    const line = `«${subject}»: ha scritto Ada.`;
    const { container } = render(
      <Thread turns={[user('u'), search('c', ['Alpha']), quoted(`${subject}\n${line}`)]} />,
    );
    await screen.findByText((_, node) => node?.tagName === 'P');
    const bubble = container.querySelector('.aura-bubble');
    expect(bubble?.textContent).toBe(`${subject}\n${line}`);
    expect([...container.querySelectorAll('.aura-bubble *')].map((node) => node.tagName)).toEqual([
      'P',
      'BR',
    ]);
    expect(container.querySelector('pre, code, a, img, button')).toBeNull();
    expect(bubble?.firstElementChild).toHaveClass('[overflow-wrap:anywhere]');
  });

  it('parts the lines of followed mails from what to answer, and leaves code alone', async () => {
    const mails = '1. «a»: ha scritto Ada.\n2. «b»: nessuna risposta.';
    const { container } = render(
      <Thread
        turns={[
          user('u'),
          quoted(`${mails}\n\nRispondi «non serve più».`),
          user('u2'),
          { ...answer('b', '```text\nun  blocco\n```'), id: 'b' },
        ]}
      />,
    );
    await screen.findByText('Rispondi «non serve più».');
    expect([...container.querySelectorAll('.aura-bubble p')].map((p) => p.textContent)).toEqual([
      mails,
      'Rispondi «non serve più».',
    ]);
    expect(container.querySelector('pre')?.textContent).toContain('un  blocco');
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
