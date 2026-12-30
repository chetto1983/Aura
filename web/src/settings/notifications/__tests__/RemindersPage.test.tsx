import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../../i18n/i18n';
import { goOffline, goOnline } from '../../../test/settingsServer';
import { emptyProfile, type ProfileDoc } from '../../profileApi';
import { RemindersPage } from '../RemindersPage';

// The channel is a field of the profile, which the server keeps whole.

const STORED = { ...emptyProfile(), name: 'Ada', defaultNotify: 'telegram' as const };

/** `writes` answers each PUT in turn; a PUT without an answer is kept. */
function serve(stored: ProfileDoc, writes: (() => Promise<Response>)[] = []) {
  const sent: ProfileDoc[] = [];
  let kept = stored;
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      if (init?.method !== 'PUT') return Promise.resolve(new Response(JSON.stringify(kept)));
      const body = JSON.parse(init.body as string) as ProfileDoc;
      sent.push(body);
      const write = writes.shift();
      if (write !== undefined) return write();
      kept = body;
      return Promise.resolve(new Response(JSON.stringify(kept)));
    }),
  );
  return sent;
}

function draw() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RemindersPage />
    </QueryClientProvider>,
  );
}

const choice = (name: string) => screen.getByRole('radio', { name });

describe('RemindersPage', () => {
  afterEach(async () => {
    vi.unstubAllGlobals();
    goOnline();
    await i18n.changeLanguage('en');
  });

  it('says where followed mails go only when WhatsApp is chosen', async () => {
    await i18n.changeLanguage('it');
    serve(STORED);
    draw();
    const sentence = /Delle mail seguite non ti avviso su WhatsApp/;
    await screen.findByRole('radio', { name: 'Telegram' });
    expect(screen.queryByText(sentence)).toBeNull();
    fireEvent.click(choice('WhatsApp'));
    expect(await screen.findByText(sentence)).toBeInTheDocument();
  });

  // No Email: a mail later is the mail tool's send_at (plan 2026-12-14, decision 15).
  it('offers today’s five channels, with the kept one chosen', async () => {
    serve(STORED);
    draw();
    expect(await screen.findByRole('radio', { name: 'Telegram' })).toBeChecked();
    expect(
      screen.getByRole('radiogroup', { name: 'Reminders, results and followed mails' }),
    ).toBeInTheDocument();
    expect(
      screen.getAllByRole('radio').map((radio) => radio.closest('label')?.textContent),
    ).toEqual(['Ask me every time', 'Telegram', 'WhatsApp', 'Aura', 'No notification']);
  });

  it('keeps a choice at once, "Ask me every time" as empty, and changes nothing else', async () => {
    const sent = serve(STORED);
    draw();
    fireEvent.click(await screen.findByRole('radio', { name: 'Ask me every time' }));
    await waitFor(() => {
      expect(sent).toEqual([{ ...STORED, defaultNotify: '' }]);
    });
    await waitFor(() => {
      expect(choice('Ask me every time')).toBeChecked();
    });
    fireEvent.click(choice('WhatsApp'));
    await waitFor(() => {
      expect(sent[1]).toEqual({ ...STORED, defaultNotify: 'whatsapp' });
    });
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('shows a choice before it is kept, and goes back to the kept one and says so if it fails', async () => {
    let refuse: () => void = () => undefined;
    serve(STORED, [
      () =>
        new Promise((resolve) => {
          refuse = () => {
            resolve(new Response('{}', { status: 500 }));
          };
        }),
    ]);
    draw();
    fireEvent.click(await screen.findByRole('radio', { name: 'WhatsApp' }));
    await waitFor(() => {
      expect(choice('WhatsApp')).toBeChecked();
    });
    await act(async () => {
      await new Promise((resolve) => {
        setTimeout(resolve);
      });
      refuse();
    });
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't save. Try again.");
    expect(choice('Telegram')).toBeChecked();
    expect(choice('WhatsApp')).not.toBeChecked();
  });

  it('goes back and says so offline, where the browser would hold the request', async () => {
    serve(STORED);
    draw();
    const whatsapp = await screen.findByRole('radio', { name: 'WhatsApp' });
    goOffline();
    fireEvent.click(whatsapp);
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't save. Try again.");
    expect(choice('Telegram')).toBeChecked();

    const sent = serve(STORED);
    await act(async () => {
      goOnline();
      await new Promise((resolve) => {
        setTimeout(resolve, 50);
      });
    });
    expect(sent).toEqual([]);
  });

  it('keeps the last of two quick choices', async () => {
    const answers: (() => void)[] = [];
    const slow = (status: number) => () =>
      new Promise<Response>((resolve) => {
        answers.push(() => {
          resolve(new Response(JSON.stringify(STORED), { status }));
        });
      });
    const sent = serve(STORED, [slow(200)]);
    draw();
    fireEvent.click(await screen.findByRole('radio', { name: 'WhatsApp' }));
    fireEvent.click(choice('No notification'));
    await waitFor(() => {
      expect(answers).toHaveLength(1);
    });
    // The second waits for the first, so the server cannot keep them in the other order.
    expect(sent.map((body) => body.defaultNotify)).toEqual(['whatsapp']);
    answers[0]?.();
    await waitFor(() => {
      expect(sent.map((body) => body.defaultNotify)).toEqual(['whatsapp', 'none']);
    });
    await waitFor(() => {
      expect(choice('No notification')).toBeChecked();
    });
  });

  it('writes nothing when the profile cannot be read again', async () => {
    const sent = serve(STORED);
    draw();
    const whatsapp = await screen.findByRole('radio', { name: 'WhatsApp' });
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'PUT') sent.push(STORED);
        return Promise.resolve(new Response('{}', { status: 502 }));
      }),
    );
    fireEvent.click(whatsapp);
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(sent).toEqual([]);
    expect(choice('Telegram')).toBeChecked();
  });

  it('offers a retry when the profile cannot be loaded, in Italian too', async () => {
    await i18n.changeLanguage('it');
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{}', { status: 502 }))),
    );
    draw();
    const retry = await screen.findByRole('button', { name: 'Riprova' });
    expect(screen.queryByRole('radio')).toBeNull();
    serve(STORED);
    fireEvent.click(retry);
    expect(await screen.findByRole('radio', { name: 'Chiedimi ogni volta' })).not.toBeChecked();
    expect(
      screen.getByText(
        'Per promemoria e risultati vale quando non indichi un canale. Le mail seguite vanno nella chat di Aura, o su Telegram se è collegato e non hai scelto né «Aura» né «Nessuna notifica».',
      ),
    ).toBeInTheDocument();
  });
});
