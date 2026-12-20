import type { ThreadMessageLike } from '@assistant-ui/react';
import { describe, expect, it } from 'vitest';
import { endsParked } from '../ExternalStoreChat_folds';

const assistant = (status: ThreadMessageLike['status']): ThreadMessageLike => ({
  role: 'assistant',
  content: [{ type: 'text', text: 'x' }],
  status,
});

describe('endsParked', () => {
  it('is true for an assistant turn parked on an interrupt', () => {
    expect(endsParked([assistant({ type: 'requires-action', reason: 'interrupt' })])).toBe(true);
  });

  it('is false for a finished, failed or empty thread', () => {
    expect(endsParked([assistant({ type: 'complete', reason: 'stop' })])).toBe(false);
    expect(endsParked([assistant({ type: 'incomplete', reason: 'error' })])).toBe(false);
    expect(endsParked([])).toBe(false);
  });

  it('is false when the parked turn is not the last message', () => {
    const user: ThreadMessageLike = { role: 'user', content: [{ type: 'text', text: 'go' }] };
    expect(
      endsParked([assistant({ type: 'requires-action', reason: 'interrupt' }), user]),
    ).toBe(false);
  });
});
