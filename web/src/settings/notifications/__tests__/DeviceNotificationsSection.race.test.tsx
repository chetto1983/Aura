import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../../i18n/i18n';
import {
  closePushBrowser,
  openPushBrowser,
  PUSH_KEY_BYTES,
  removedPush,
  savedPush,
  servePush,
} from '../../../test/pushBrowser';
import { DeviceNotificationsSection } from '../DeviceNotificationsSection';
import { turnOffPush } from '../pushDevice';

// The section over the real pushDevice, with a server that takes 800 ms for each answer: what the
// person pressed last is what the browser and the server are left with.

const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
const toggle = () => screen.getByRole('switch');

function draw() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <DeviceNotificationsSection onOpenRemoteAccess={null} />
    </QueryClientProvider>,
  );
}

describe('DeviceNotificationsSection on a slow server', () => {
  beforeEach(() => {
    localStorage.clear();
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
    closePushBrowser();
  });

  it.each([100, 850, 1200, 1500, 1700, 2300])(
    'stays off when it is pressed %i ms into a read',
    async (pressedAt) => {
      const writes = servePush({ delay: 800 });
      const browser = openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
      draw();
      await wait(5000);
      expect(toggle()).toBeChecked();

      window.dispatchEvent(new Event('visibilitychange'));
      await wait(pressedAt);
      fireEvent.click(toggle());
      await wait(10_000);
      expect(toggle()).not.toBeChecked();
      expect(toggle()).toBeEnabled();
      expect(browser.held()).toBeNull();
      expect(browser.subscribe).not.toHaveBeenCalled();
      expect(writes.at(-1)).toEqual(removedPush());
    },
  );

  it('is busy until the newer worker is in place', async () => {
    servePush();
    const browser = openPushBrowser({ pending: 'installing' });
    draw();
    await wait(100);
    fireEvent.click(toggle());
    await wait(60_000);
    expect(toggle()).toBeDisabled();
    expect(toggle()).not.toBeChecked();
    browser.step('activated');
    await wait(100);
    expect(toggle()).toBeChecked();
    expect(toggle()).toBeEnabled();
  });

  // An off from another tab, or a sign-out, is not a question left without an answer.
  it('says nothing about the question when an off cancels the wait', async () => {
    servePush();
    const browser = openPushBrowser({ pending: 'installing' });
    draw();
    await wait(100);
    fireEvent.click(toggle());
    await wait(100);
    await act(() => turnOffPush());
    browser.step('activated');
    await wait(100);
    expect(toggle()).not.toBeChecked();
    expect(toggle()).toBeEnabled();
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('saves the device once for one press', async () => {
    const writes = servePush({ delay: 800 });
    openPushBrowser();
    draw();
    await wait(5000);
    fireEvent.click(toggle());
    await wait(10_000);
    expect(toggle()).toBeChecked();
    expect(writes).toEqual([savedPush(1)]);
  });
});
