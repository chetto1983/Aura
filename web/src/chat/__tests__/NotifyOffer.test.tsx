import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../i18n/i18n';
import {
  closePushBrowser,
  openPushBrowser,
  PUSH_KEY_BYTES,
  savedPush,
  servePush,
  setNavigator,
} from '../../test/pushBrowser';
import { NotifyOffer } from '../NotifyOffer';

const QUESTION = 'Should I tell you even when Aura is closed?';
const settle = () => act(() => new Promise((resolve) => setTimeout(resolve, 20)));
const offer = () => screen.queryByText(QUESTION);
const button = (name: string) => screen.getByRole('button', { name });

function draw(waiting = false) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const tree = (now: boolean) => (
    <QueryClientProvider client={client}>
      <NotifyOffer waiting={now} />
    </QueryClientProvider>
  );
  const view = render(tree(waiting));
  return {
    ...view,
    card: (now: boolean) => {
      view.rerender(tree(now));
    },
  };
}

/** A card was raised and answered. */
function answered() {
  const view = draw(true);
  view.card(false);
  return view;
}

beforeEach(() => {
  localStorage.clear();
});

afterEach(async () => {
  vi.restoreAllMocks();
  closePushBrowser();
  await i18n.changeLanguage('en');
});

describe('NotifyOffer', () => {
  it('asks nothing, of the server or the browser, before a card was raised', async () => {
    servePush();
    const register = vi.fn();
    openPushBrowser({ register });
    draw();
    await settle();
    expect(offer()).toBeNull();
    expect(fetch).not.toHaveBeenCalled();
    expect(register).not.toHaveBeenCalled();
  });

  it('is offered once a card was raised, never while one waits', async () => {
    servePush();
    openPushBrowser();
    const view = draw(true);
    await settle();
    expect(offer()).toBeNull();
    view.card(false);
    expect(await screen.findByText(QUESTION)).toBeInTheDocument();
    view.card(true);
    expect(offer()).toBeNull();
  });

  it('is offered again at the next start of this browser', async () => {
    servePush();
    openPushBrowser();
    answered().unmount();
    draw();
    expect(await screen.findByText(QUESTION)).toBeInTheDocument();
  });

  it('says it in Italian, word for word', async () => {
    servePush();
    openPushBrowser();
    await i18n.changeLanguage('it');
    answered();
    expect(await screen.findByText('Vuoi che ti avvisi anche ad Aura chiusa?')).toBeInTheDocument();
    expect(button('Attiva')).toBeInTheDocument();
    expect(button('Non ora')).toBeInTheDocument();
  });

  it('turns notifications on inside the press, and is done', async () => {
    const writes = servePush();
    const browser = openPushBrowser();
    answered();
    await screen.findByText(QUESTION);
    fireEvent.click(button('Turn on'));
    expect(browser.notification.requestPermission).toHaveBeenCalledOnce();
    await waitFor(() => {
      expect(offer()).toBeNull();
    });
    expect(writes).toEqual([savedPush(1)]);
    expect(localStorage.getItem('aura.push.offer.done')).not.toBeNull();
  });

  it('is busy, and still only asking, while the worker is on its way', async () => {
    const writes = servePush();
    const browser = openPushBrowser({ pending: 'installing' });
    const view = answered();
    await screen.findByText(QUESTION);
    fireEvent.click(button('Turn on'));
    await settle();
    expect(button('Turn on')).toBeDisabled();
    expect(button('Turn on')).toHaveAttribute('aria-busy', 'true');
    expect(button('Not now')).toBeDisabled();
    // A card meanwhile hides it, and it is still under way afterwards.
    view.card(true);
    view.card(false);
    expect(button('Turn on')).toBeDisabled();
    expect(writes).toEqual([]);
    await act(() => {
      browser.step('activated');
      return Promise.resolve();
    });
    await waitFor(() => {
      expect(offer()).toBeNull();
    });
  });

  it('stays when the question is closed without an answer', async () => {
    servePush();
    openPushBrowser({ answer: 'default' });
    answered();
    await screen.findByText(QUESTION);
    fireEvent.click(button('Turn on'));
    await settle();
    expect(button('Turn on')).toBeEnabled();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('leaves when notifications are refused', async () => {
    servePush();
    openPushBrowser({ answer: 'denied' });
    answered();
    await screen.findByText(QUESTION);
    fireEvent.click(button('Turn on'));
    await waitFor(() => {
      expect(offer()).toBeNull();
    });
  });

  it('says it could not save, and stays', async () => {
    servePush({ put: 500 });
    openPushBrowser();
    answered();
    await screen.findByText(QUESTION);
    fireEvent.click(button('Turn on'));
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't save. Try again.");
    expect(button('Turn on')).toBeEnabled();
  });

  it('is hidden for good by Not now', async () => {
    servePush();
    openPushBrowser();
    const view = answered();
    await screen.findByText(QUESTION);
    fireEvent.click(button('Not now'));
    expect(offer()).toBeNull();
    view.card(true);
    view.card(false);
    await settle();
    expect(offer()).toBeNull();
    view.unmount();
    answered();
    await settle();
    expect(offer()).toBeNull();
  });

  it('is done when notifications were turned on elsewhere', async () => {
    servePush();
    openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
    answered();
    await waitFor(() => {
      expect(localStorage.getItem('aura.push.offer.done')).not.toBeNull();
    });
    expect(offer()).toBeNull();
  });

  it.each([
    [
      'blocked',
      () => {
        openPushBrowser({ permission: 'denied' });
      },
    ],
    [
      'in an iPhone tab',
      () => {
        openPushBrowser();
        Reflect.deleteProperty(window, 'PushManager');
        setNavigator('standalone', false);
      },
    ],
    [
      'without a worker',
      () => {
        openPushBrowser();
        Reflect.deleteProperty(navigator, 'serviceWorker');
      },
    ],
  ])('is not offered %s', async (_, open) => {
    servePush();
    open();
    answered();
    await settle();
    expect(offer()).toBeNull();
  });

  it('is not offered by a server that sends no notifications', async () => {
    servePush({ key: 503 });
    openPushBrowser();
    answered();
    await settle();
    expect(offer()).toBeNull();
  });

  it('works with a storage that refuses', async () => {
    servePush();
    openPushBrowser();
    for (const method of ['getItem', 'setItem'] as const) {
      vi.spyOn(Storage.prototype, method).mockImplementation(() => {
        throw new DOMException('refused', 'SecurityError');
      });
    }
    answered();
    await screen.findByText(QUESTION);
    fireEvent.click(button('Not now'));
    expect(offer()).toBeNull();
  });
});
