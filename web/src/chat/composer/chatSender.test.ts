import { describe, expect, it, vi } from 'vitest';
import { registerChatSender, sendToChat } from './chatSender';

describe('chatSender', () => {
  it('sends through the open composer, and through none once it closed', () => {
    expect(sendToChat('a')).toBe(false);
    const first = vi.fn(() => true);
    const closeFirst = registerChatSender(first);
    expect(sendToChat('b')).toBe(true);
    const second = vi.fn(() => false);
    const closeSecond = registerChatSender(second);
    // A composer that closes after another opened takes nothing with it.
    closeFirst();
    expect(sendToChat('c')).toBe(false);
    expect(second).toHaveBeenCalledExactlyOnceWith('c');
    closeSecond();
    expect(sendToChat('d')).toBe(false);
    expect(first).toHaveBeenCalledExactlyOnceWith('b');
  });
});
