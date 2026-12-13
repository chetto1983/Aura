import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../i18n/i18n';
import { MemoryTidyRow } from '../MemoryTidyRow';
import type { MemoryTidyStatus } from '../memoryTidyApi';

// The server is fetch itself, so the 503 and the failed save are read as the browser reads them.

const OFF: MemoryTidyStatus = { enabled: false, next_run_at: null, last_run_failed: false };
// 02:00 in UTC is 03:00 in Rome.
const ON: MemoryTidyStatus = {
  enabled: true,
  next_run_at: '2026-12-13T02:00:00Z',
  tz: 'Europe/Rome',
  last_run_failed: false,
};

interface Answer {
  readonly status: number;
  readonly body: unknown;
}

function serve(read: Answer, write?: Answer) {
  const sent: unknown[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      const put = init?.method === 'PUT';
      if (put) sent.push(JSON.parse(init.body as string));
      const answer = put && write !== undefined ? write : read;
      return Promise.resolve(
        new Response(JSON.stringify(answer.body), {
          status: answer.status,
          headers: { 'Content-Type': 'application/json' },
        }),
      );
    }),
  );
  return sent;
}

function draw() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryTidyRow />
    </QueryClientProvider>,
  );
}

describe('MemoryTidyRow', () => {
  afterEach(async () => {
    vi.unstubAllGlobals();
    await i18n.changeLanguage('en');
  });

  it('is off until the person turns it on, and says what it would do', async () => {
    serve({ status: 200, body: OFF });
    draw();
    const toggle = await screen.findByRole('switch', { name: 'Memory tidy' });
    expect(toggle).not.toBeChecked();
    expect(toggle).toHaveAccessibleDescription(
      'Every Sunday at 03:00 Aura tidies duplicates and muddled sentences in your memory. It deletes nothing, and writes to you only if something changed or it has a question.',
    );
  });

  it('says the next run on the task’s own clock once it is on', async () => {
    const sent = serve({ status: 200, body: OFF }, { status: 200, body: ON });
    draw();
    fireEvent.click(await screen.findByRole('switch', { name: 'Memory tidy' }));
    await waitFor(() => {
      expect(screen.getByRole('switch')).toHaveAccessibleDescription(
        /Every Sunday at 03:00 · next Sun, Dec 13, 03:00/,
      );
    });
    expect(screen.getByRole('switch')).toBeChecked();
    expect(sent).toEqual([{ enabled: true }]);
  });

  it('turns off', async () => {
    const sent = serve({ status: 200, body: ON }, { status: 200, body: OFF });
    draw();
    const toggle = await screen.findByRole('switch');
    expect(toggle).toBeChecked();
    fireEvent.click(toggle);
    await waitFor(() => {
      expect(screen.getByRole('switch')).not.toBeChecked();
    });
    expect(sent).toEqual([{ enabled: false }]);
  });

  it('says a failed run, and promises another only while it is on', async () => {
    serve({ status: 200, body: { ...ON, last_run_failed: true } });
    const on = draw();
    expect(
      await screen.findByText('The last run failed. Aura tries again at the next one.'),
    ).toBeInTheDocument();
    on.unmount();

    serve({ status: 200, body: { ...OFF, last_run_failed: true } });
    draw();
    expect(await screen.findByText('The last run failed.')).toBeInTheDocument();
  });

  it('puts the switch back when the save fails, and says so', async () => {
    serve({ status: 200, body: OFF }, { status: 500, body: { error: 'memory_tidy_failed' } });
    draw();
    fireEvent.click(await screen.findByRole('switch'));
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not save. Try again.');
    expect(screen.getByRole('switch')).not.toBeChecked();
  });

  it('draws nothing where there is no memory to tidy', async () => {
    serve({ status: 503, body: { error: 'memory_tidy_unavailable' } });
    const { container } = draw();
    await waitFor(() => {
      expect(fetch).toHaveBeenCalled();
    });
    await Promise.resolve();
    expect(container).toBeEmptyDOMElement();
  });

  it('says it could not read the switch instead of vanishing', async () => {
    serve({ status: 500, body: { error: 'memory_tidy_failed' } });
    draw();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Could not read the memory tidy. Try again later.',
    );
    expect(screen.getByText('Memory tidy')).toBeInTheDocument();
    expect(screen.queryByRole('switch')).not.toBeInTheDocument();
  });

  it('speaks Italian', async () => {
    await i18n.changeLanguage('it');
    serve({ status: 200, body: OFF });
    draw();
    expect(
      await screen.findByRole('switch', { name: 'Riordino della memoria' }),
    ).toHaveAccessibleDescription(
      'Ogni domenica alle 03:00 Aura sistema doppioni e frasi confuse nella tua memoria. Non cancella nulla e ti scrive solo se cambia qualcosa o ha una domanda.',
    );
  });
});
