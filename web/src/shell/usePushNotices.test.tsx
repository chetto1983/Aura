import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import { keepPushSaved } from '../settings/notifications/pushDevice';
import { usePushNotices } from './usePushNotices';

vi.mock('../settings/notifications/pushDevice', () => ({ keepPushSaved: vi.fn() }));

const follow = vi.fn();
const openMail = vi.fn();

function Cockpit() {
  usePushNotices(follow, openMail);
  return <output>cockpit</output>;
}

function open() {
  return render(<Cockpit />);
}

function tell(container: EventTarget, data: unknown) {
  act(() => {
    container.dispatchEvent(new MessageEvent('message', { data }));
  });
}

describe('usePushNotices', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    Reflect.deleteProperty(navigator, 'serviceWorker');
  });

  it('saves the device once at start, and hands on the address of a tapped notification', () => {
    const container = new EventTarget();
    Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: container });
    const { unmount } = open();
    expect(keepPushSaved).toHaveBeenCalledOnce();
    for (const other of [null, 'x', { type: 'x', path: '/c/1' }, { type: 'aura:open', path: 7 }]) {
      tell(container, other);
    }
    expect(follow).not.toHaveBeenCalled();
    expect(openMail).not.toHaveBeenCalled();
    tell(container, { type: 'gofer:notification', url: 'https://aura.test/MailClient/folder/1' });
    expect(openMail).toHaveBeenCalledOnce();
    expect(follow).not.toHaveBeenCalled();
    tell(container, { type: 'aura:open', path: '/c/42' });
    expect(follow).toHaveBeenCalledExactlyOnceWith('/c/42');
    expect(keepPushSaved).toHaveBeenCalledOnce();
    unmount();
    tell(container, { type: 'aura:open', path: '/c/43' });
    expect(follow).toHaveBeenCalledOnce();
  });

  it('starts in a browser with no workers', () => {
    open();
    expect(screen.getByRole('status')).toHaveTextContent('cockpit');
  });
});
