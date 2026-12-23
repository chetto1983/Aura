import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../../i18n/i18n';
import { goOffline, goOnline } from '../../../test/settingsServer';
import { QuietHoursSection } from '../QuietHoursSection';

// The server is fetch itself: what the section reads and what it sends are the wire's own words.

interface Answer {
  readonly status: number;
  readonly body: unknown;
}

function serve(read: Answer, write?: Answer) {
  const sent: unknown[] = [];
  const urls: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      urls.push(url);
      const put = init?.method === 'PUT';
      if (put) sent.push(JSON.parse(init.body as string));
      const answer = put ? (write ?? { status: 200, body: JSON.parse(init.body as string) }) : read;
      return Promise.resolve(
        new Response(JSON.stringify(answer.body), {
          status: answer.status,
          headers: { 'Content-Type': 'application/json' },
        }),
      );
    }),
  );
  return { sent, urls };
}

function draw() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <QuietHoursSection />
    </QueryClientProvider>,
  );
}

const LAST = 'aura.quiet-hours.last';
const EARLY = { start: '22:00', end: '07:30' };

async function press(on: boolean) {
  const name = 'Do not disturb';
  fireEvent.click(await screen.findByRole('switch', { name }));
  await waitFor(() => {
    const toggle = screen.getByRole('switch', { name });
    if (on) expect(toggle).toBeChecked();
    else expect(toggle).not.toBeChecked();
    expect(toggle).toBeEnabled();
  });
}

function reachable(element: HTMLElement) {
  element.focus();
  expect(document.activeElement).toBe(element);
}

describe('QuietHoursSection', () => {
  afterEach(async () => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
    localStorage.clear();
    goOnline();
    await i18n.changeLanguage('en');
  });

  it('is off until the person turns it on, and then keeps the night quiet', async () => {
    const { sent, urls } = serve({ status: 200, body: {} });
    draw();
    const toggle = await screen.findByRole('switch', { name: 'Do not disturb' });
    expect(toggle).not.toBeChecked();
    expect(screen.queryByLabelText('From')).toBeNull();
    fireEvent.click(toggle);
    await waitFor(() => {
      expect(screen.getByRole('switch', { name: 'Do not disturb' })).toBeChecked();
    });
    expect(sent).toEqual([{ start: '22:00', end: '07:00' }]);
    expect(screen.getByLabelText('From')).toHaveValue('22:00');
    expect(screen.getByLabelText('To')).toHaveValue('07:00');
    expect(urls.every((url) => url === '/api/quiet-hours')).toBe(true);
  });

  it('saves a new window, and turns it off with an empty body', async () => {
    const { sent } = serve({ status: 200, body: { start: '22:00', end: '07:00' } });
    draw();
    const to = await screen.findByLabelText('To');
    fireEvent.change(to, { target: { value: '06:30' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(sent).toEqual([{ start: '22:00', end: '06:30' }]);
    });
    fireEvent.click(screen.getByRole('switch', { name: 'Do not disturb' }));
    await waitFor(() => {
      expect(sent).toEqual([{ start: '22:00', end: '06:30' }, {}]);
    });
    await waitFor(() => {
      expect(screen.queryByLabelText('From')).toBeNull();
    });
  });

  it('turns on again with the window it had', async () => {
    const { sent } = serve({ status: 200, body: EARLY });
    draw();
    await press(false);
    await press(true);
    expect(sent).toEqual([{}, EARLY]);
    expect(screen.getByLabelText('To')).toHaveValue('07:30');
  });

  it('turns on again with the last window saved, after a reload too', async () => {
    serve({ status: 200, body: EARLY });
    const { unmount } = draw();
    fireEvent.change(await screen.findByLabelText('From'), { target: { value: '23:15' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    });
    await press(false);
    unmount();

    const { sent } = serve({ status: 200, body: {} });
    draw();
    await press(true);
    expect(sent).toEqual([{ start: '23:15', end: '07:30' }]);
  });

  it('shows the window the server says is on, and remembers that one', async () => {
    localStorage.setItem(LAST, '20:00-06:00');
    const { sent } = serve({ status: 200, body: EARLY });
    draw();
    expect(await screen.findByLabelText('From')).toHaveValue('22:00');
    expect(screen.getByLabelText('To')).toHaveValue('07:30');
    await press(false);
    await press(true);
    expect(sent).toEqual([{}, EARLY]);
  });

  it.each([
    '',
    'null',
    '22:00',
    '24:00-07:00',
    '22:60-07:00',
    '7:00-8:00',
    '22:00-22:00',
    'x22:00-07:30',
  ])('takes the night for a remembered window that is none: %j', async (kept) => {
    localStorage.setItem(LAST, kept);
    const { sent } = serve({ status: 200, body: {} });
    draw();
    await press(true);
    expect(sent).toEqual([{ start: '22:00', end: '07:00' }]);
  });

  it('works where the browser keeps nothing, with the night', async () => {
    for (const method of ['getItem', 'setItem'] as const) {
      vi.spyOn(Storage.prototype, method).mockImplementation(() => {
        throw new DOMException('denied', 'SecurityError');
      });
    }
    const { sent } = serve({ status: 200, body: EARLY });
    draw();
    await press(false);
    await press(true);
    expect(sent).toEqual([{}, { start: '22:00', end: '07:00' }]);
  });

  it('labels every control and lets the keyboard reach it', async () => {
    serve({ status: 200, body: { start: '22:00', end: '07:00' } });
    draw();
    const from = await screen.findByLabelText('From');
    fireEvent.change(from, { target: { value: '23:00' } });
    reachable(screen.getByRole('switch', { name: 'Do not disturb' }));
    reachable(from);
    reachable(screen.getByLabelText('To'));
    reachable(screen.getByRole('button', { name: 'Save' }));
  });

  it('will not save a window that starts when it ends', async () => {
    const { sent } = serve({ status: 200, body: { start: '22:00', end: '07:00' } });
    draw();
    fireEvent.change(await screen.findByLabelText('To'), { target: { value: '22:00' } });
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    expect(screen.getByText('The start and the end must differ.')).toBeInTheDocument();
    expect(sent).toEqual([]);
  });

  it('says so when the server refuses the window', async () => {
    serve(
      { status: 200, body: { start: '22:00', end: '07:00' } },
      { status: 400, body: { error: 'quiet_hours_invalid' } },
    );
    draw();
    fireEvent.change(await screen.findByLabelText('From'), { target: { value: '21:00' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't save. Try again.");
  });

  it('stays off and says so offline', async () => {
    serve({ status: 200, body: {} });
    draw();
    const toggle = await screen.findByRole('switch', { name: 'Do not disturb' });
    goOffline();
    fireEvent.click(toggle);
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't save. Try again.");
    expect(toggle).not.toBeChecked();
    expect(toggle).toBeEnabled();
  });

  it('draws nothing where there is no database, and says so when it cannot read', async () => {
    serve({ status: 503, body: { error: 'quiet_hours_unavailable' } });
    const { container, unmount } = draw();
    await waitFor(() => {
      expect(container).toBeEmptyDOMElement();
    });
    unmount();
    vi.unstubAllGlobals();
    serve({ status: 500, body: { error: 'quiet_hours_failed' } });
    draw();
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't read your quiet hours.");
  });

  it('speaks Italian', async () => {
    await i18n.changeLanguage('it');
    serve({ status: 200, body: { start: '22:00', end: '07:00' } });
    draw();
    expect(await screen.findByRole('switch', { name: 'Non disturbare' })).toBeChecked();
    expect(screen.getByLabelText('Dalle')).toHaveValue('22:00');
    expect(screen.getByLabelText('Alle')).toHaveValue('07:00');
    expect(screen.getByRole('button', { name: 'Salva' })).toBeInTheDocument();
  });
});
