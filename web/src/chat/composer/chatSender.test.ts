import { describe, expect, it, vi } from 'vitest';
import { registerChatSender, returnToSender, sendToChat } from './chatSender';

const nothing = () => undefined;

describe('chatSender', () => {
  it('sends through the open composer, and through none once it closed', () => {
    expect(sendToChat('a', nothing)).toBe(false);
    const first = vi.fn(() => true);
    const closeFirst = registerChatSender(first);
    expect(sendToChat('b', nothing)).toBe(true);
    const second = vi.fn(() => false);
    const closeSecond = registerChatSender(second);
    // A composer that closes after another opened takes nothing with it.
    closeFirst();
    expect(sendToChat('c', nothing)).toBe(false);
    expect(second).toHaveBeenCalledExactlyOnceWith('c');
    closeSecond();
    expect(sendToChat('d', nothing)).toBe(false);
    expect(first).toHaveBeenCalledExactlyOnceWith('b');
  });

  it('hands back a text that did not get there to who sent it, once', () => {
    const undelivered = vi.fn();
    const refused = vi.fn();
    const close = registerChatSender((text) => text !== 'refused');
    sendToChat('changes\n', undelivered);
    sendToChat('refused', refused);
    expect(returnToSender('typed by hand')).toBe(false);
    expect(undelivered).not.toHaveBeenCalled();
    // A second one goes while the first is still being retried.
    const later = vi.fn();
    sendToChat('more changes', later);
    expect(returnToSender('more changes')).toBe(true);
    expect(returnToSender('changes')).toBe(true);
    expect(undelivered).toHaveBeenCalledOnce();
    expect(later).toHaveBeenCalledOnce();
    // The same words sent by hand afterwards are the composer's.
    expect(returnToSender('changes')).toBe(false);
    expect(returnToSender('refused')).toBe(false);
    expect(refused).not.toHaveBeenCalled();
    close();
  });
});
