import {
  AssistantRuntimeProvider,
  ThreadPrimitive,
  useExternalStoreRuntime,
  type ThreadMessageLike,
} from '@assistant-ui/react';
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import '@/i18n/i18n';
import { ThreadScrollToEnd } from '../ThreadScrollToEnd';

const MESSAGES = [{ role: 'user' as const, content: 'hello' }];

function Thread({ label, empty }: { readonly label?: string; readonly empty?: boolean }) {
  const runtime = useExternalStoreRuntime<ThreadMessageLike>({
    messages: empty === true ? [] : MESSAGES,
    convertMessage: (m) => m,
    onNew: () => Promise.resolve(),
  });
  return (
    <AssistantRuntimeProvider runtime={runtime}>
      <ThreadPrimitive.Root>
        <ThreadPrimitive.Viewport />
        <ThreadScrollToEnd {...(label === undefined ? {} : { label })} />
      </ThreadPrimitive.Root>
    </AssistantRuntimeProvider>
  );
}

describe('ThreadScrollToEnd', () => {
  it('names the way back to the last message, and is off at the end', () => {
    render(<Thread />);
    const button = screen.getByRole('button', { name: 'Go to the last message' });
    expect(button.hasAttribute('disabled')).toBe(true);
  });

  it('takes the name a caller gives it', () => {
    render(<Thread label="Latest activity" />);
    expect(screen.getByRole('button', { name: 'Latest activity' })).toBeDefined();
  });

  it('is not there on an empty thread', () => {
    render(<Thread empty />);
    expect(screen.queryByRole('button')).toBeNull();
  });
});
