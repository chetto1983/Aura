import { act, renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import '../i18n/i18n';
import { useSteerSend } from './ExternalStoreChat_steer';

describe('the notice of a redirected message', () => {
  it('says nothing of a message of another chat', () => {
    const rendered = renderHook(
      ({ threadId }: { threadId: string }) =>
        useSteerSend({
          threadId,
          liveRunId: undefined,
          activeRunIdRef: { current: 'run-7' },
          isRunningRef: { current: true },
          setMessages: vi.fn(),
        }),
      { initialProps: { threadId: 'conv-1' } },
    );
    act(() => {
      rendered.result.current.onFrame({
        conversation_id: 'conv-1',
        round: 1,
        steers: [
          { id: 'steer-4', source: 'cockpit', text: 'x', delivery: 'auto_delivery_next_turn' },
        ],
      });
    });
    expect(rendered.result.current.notice?.kind).toBe('autoDelivered');
    rendered.rerender({ threadId: 'conv-2' });
    expect(rendered.result.current.notice).toBeUndefined();
    rendered.rerender({ threadId: 'conv-1' });
    expect(rendered.result.current.notice).toBeUndefined();
  });
});
