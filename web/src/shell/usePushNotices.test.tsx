import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router';
import { keepPushSaved } from '../settings/notifications/pushDevice';
import { usePushNotices } from './usePushNotices';

vi.mock('../settings/notifications/pushDevice', () => ({ keepPushSaved: vi.fn() }));

const showChat = vi.fn();

function Cockpit() {
  usePushNotices(showChat);
  return <output>{useLocation().pathname}</output>;
}

function open() {
  return render(
    <MemoryRouter initialEntries={['/documents']}>
      <Cockpit />
    </MemoryRouter>,
  );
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

  it('saves the device once at start, and follows a tapped notification into the chat', () => {
    const container = new EventTarget();
    Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: container });
    const { unmount } = open();
    expect(keepPushSaved).toHaveBeenCalledOnce();
    for (const other of [null, 'x', { type: 'x', path: '/c/1' }, { type: 'aura:open', path: 7 }]) {
      tell(container, other);
    }
    expect(showChat).not.toHaveBeenCalled();
    tell(container, { type: 'aura:open', path: '/c/42' });
    expect(showChat).toHaveBeenCalledOnce();
    expect(screen.getByRole('status')).toHaveTextContent('/c/42');
    expect(keepPushSaved).toHaveBeenCalledOnce();
    unmount();
    tell(container, { type: 'aura:open', path: '/c/43' });
    expect(showChat).toHaveBeenCalledOnce();
  });

  it('starts in a browser with no workers', () => {
    open();
    expect(screen.getByRole('status')).toHaveTextContent('/documents');
  });
});
