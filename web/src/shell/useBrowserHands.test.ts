import { act, renderHook } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { useBrowserHands } from './useBrowserHands';

function hands() {
  return renderHook(({ conversation }) => useBrowserHands(conversation), {
    initialProps: { conversation: 'conv-1' },
  });
}

describe('useBrowserHands', () => {
  it('says which page is in the person’s hands, and counts the times one is let go', () => {
    const { result } = hands();
    act(() => {
      // Every view says so when it opens: nothing has been let go.
      result.current.browserDriven('lavoro', false);
    });
    expect(result.current).toMatchObject({ drivenSession: null, browserFreed: 0 });
    act(() => {
      result.current.browserDriven('lavoro', true);
    });
    expect(result.current).toMatchObject({ drivenSession: 'lavoro', browserFreed: 0 });
    act(() => {
      result.current.browserLeft('altro');
    });
    expect(result.current).toMatchObject({ drivenSession: 'lavoro', browserFreed: 1 });
    act(() => {
      result.current.browserDriven('lavoro', false);
      result.current.browserDriven('lavoro', false);
    });
    expect(result.current).toMatchObject({ drivenSession: null, browserFreed: 2 });
    expect(result.current.handedBack).toBeNull();
  });

  it('tells one hand-back from the next, and none from a view that only closed', () => {
    const { result } = hands();
    act(() => {
      result.current.browserDriven('lavoro', true);
      result.current.browserLeft('lavoro');
    });
    expect(result.current.handedBack).toBeNull();
    act(() => {
      result.current.browserDriven('lavoro', true);
      result.current.handBack('lavoro');
    });
    expect(result.current).toMatchObject({
      drivenSession: null,
      handedBack: { session: 'lavoro', seq: 1 },
    });
    act(() => {
      result.current.handBack('lavoro');
    });
    expect(result.current.handedBack?.seq).toBe(2);
  });

  it('keeps a hand-back to the conversation it was made in, also one that lands late', () => {
    const { result, rerender } = hands();
    const { handBack } = result.current;
    rerender({ conversation: 'conv-2' });
    act(() => {
      handBack('default');
    });
    expect(result.current.handedBack).toBeNull();
  });
});
