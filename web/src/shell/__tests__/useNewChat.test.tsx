import { afterEach, describe, expect, it, vi } from 'vitest';
import { renderHook } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createElement, type ReactNode } from 'react';
import { readUnsent, writeUnsent } from '../../chat/unsentText';
import { useNewChat } from '../useNewChat';

function hook(open: string) {
  const shell = { setSelectedId: vi.fn(), showAddress: vi.fn(), resetUsage: vi.fn() };
  const { result } = renderHook(
    () =>
      useNewChat({
        activeThreadId: open,
        identityId: 'ada',
        selectedIdRef: { current: open },
        ...shell,
      }),
    {
      wrapper: ({ children }: { children: ReactNode }) =>
        createElement(QueryClientProvider, { client: new QueryClient() }, children),
    },
  );
  return { give: result.current.giveBackToNewChat, ...shell };
}

afterEach(() => {
  localStorage.clear();
});

describe('a first send that was not taken', () => {
  it('puts it back ahead of what was typed since, keeping what waits on the empty page', () => {
    writeUnsent('new.ada', 'a draft started later');
    writeUnsent('made', 'typed while it ran');
    const { give, setSelectedId } = hook('made');
    give('made', 'the first message');
    expect(readUnsent('new.ada')).toBe(
      'the first message\n\ntyped while it ran\n\na draft started later',
    );
    expect(readUnsent('made')).toBe('');
    expect(setSelectedId).toHaveBeenCalledWith('');
  });

  it('leaves the person on another chat where they are', () => {
    writeUnsent('other', 'for the other chat');
    const { give, setSelectedId, showAddress } = hook('other');
    give('made', 'the first message');
    expect(readUnsent('new.ada')).toBe('the first message');
    expect(readUnsent('other')).toBe('for the other chat');
    expect(setSelectedId).not.toHaveBeenCalled();
    expect(showAddress).not.toHaveBeenCalled();
  });
});
