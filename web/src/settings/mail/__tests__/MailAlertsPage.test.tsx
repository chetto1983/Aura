import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../../i18n/i18n';
import { InDataRouter } from '../../../test/dataRouter';
import { goOffline, goOnline } from '../../../test/settingsServer';
import { ImportantMailRows, MailAlertsPage } from '../MailAlertsPage';

// The switch on Notifications and the page it opens. The server is fetch itself: what they read
// and what they send are the wire's own words.

interface Answer {
  readonly status: number;
  readonly body: unknown;
}

const OFF = { enabled: false, sentence: '', memory: false, documents: false };
const MEASURED =
  'Avvisami per le mail di clienti, colleghi e persone con cui sto trattando qualcosa, e per scadenze o problemi che richiedono una mia azione.';
const MAIL = { name: 'Important mail' };
const MEMORY = { name: 'Add what Aura remembers about the sender' };
const DOCUMENTS = { name: 'Add your documents' };

// A PUT answers as the server does: the status after the change, from what it kept.
function serve(read: Answer, write?: Answer) {
  const sent: unknown[] = [];
  let kept = read.body as Record<string, unknown>;
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      let answer = read;
      if (init?.method === 'PUT') {
        const change = JSON.parse(init.body as string) as Record<string, unknown>;
        sent.push(change);
        if (write === undefined) kept = { ...kept, ...change };
        answer = write ?? { status: 200, body: kept };
      }
      return Promise.resolve(
        new Response(JSON.stringify(answer.body), {
          status: answer.status,
          headers: { 'Content-Type': 'application/json' },
        }),
      );
    }),
  );
  return { sent };
}

/** Reads `OFF`, and keeps the save until it is released. */
function holdTheSave() {
  let release: (answer: Response) => void = () => undefined;
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) =>
      init?.method === 'PUT'
        ? new Promise<Response>((resolve) => {
            release = resolve;
          })
        : Promise.resolve(new Response(JSON.stringify(OFF), { status: 200 })),
    ),
  );
  return (body: unknown) => {
    release(new Response(JSON.stringify(body), { status: 200 }));
  };
}

function draw(
  shown: ReactNode,
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } }),
) {
  return render(
    <QueryClientProvider client={client}>
      <InDataRouter>{shown}</InDataRouter>
    </QueryClientProvider>,
  );
}
const drawRows = (open = vi.fn()) => draw(<ImportantMailRows onOpen={open} />);
const drawPage = (open = vi.fn()) => draw(<MailAlertsPage onOpenNotifications={open} />);

function reachable(element: HTMLElement) {
  element.focus();
  expect(document.activeElement).toBe(element);
}

afterEach(async () => {
  vi.unstubAllGlobals();
  goOnline();
  await i18n.changeLanguage('en');
});

/** The switch once its read has answered: until then it is there, and not to be pressed. */
async function known() {
  await waitFor(() => {
    expect(screen.getByRole('switch', MAIL)).toBeEnabled();
  });
  return screen.getByRole('switch', MAIL);
}

describe('ImportantMailRows', () => {
  it('is off until the person turns it on, and the switch reads and writes enabled', async () => {
    const { sent } = serve({ status: 200, body: OFF });
    drawRows();
    const toggle = await known();
    expect(toggle).not.toBeChecked();
    fireEvent.click(toggle);
    await waitFor(() => {
      expect(screen.getByRole('switch', MAIL)).toBeChecked();
    });
    expect(sent).toEqual([{ enabled: true }]);
    fireEvent.click(screen.getByRole('switch', MAIL));
    await waitFor(() => {
      expect(sent).toEqual([{ enabled: true }, { enabled: false }]);
    });
    await waitFor(() => {
      expect(screen.getByRole('switch', MAIL)).not.toBeChecked();
    });
  });

  it('says under the switch what is sent, and to which route', async () => {
    serve({ status: 200, body: OFF });
    drawRows();
    const toggle = await known();
    const consent = screen.getByText(/sender, the subject and the first 600 characters/);
    expect(consent).toHaveTextContent('have a model read');
    expect(toggle).toHaveAccessibleDescription(consent.textContent ?? '');
  });

  it('leads to which mail matters only while it is on', async () => {
    const open = vi.fn();
    serve({ status: 200, body: OFF });
    drawRows(open);
    const toggle = await known();
    const words = screen.getByRole('button', { name: 'Which mail matters' });
    expect(words).toBeDisabled();
    fireEvent.click(toggle);
    await waitFor(() => {
      expect(words).toBeEnabled();
    });
    fireEvent.click(words);
    expect(open).toHaveBeenCalledOnce();
  });

  it.each([OFF, { ...OFF, enabled: true }])(
    'has its rows in place before the read answers %j, and moves nothing then',
    async (stored) => {
      serve({ status: 200, body: stored });
      const { container } = drawRows();
      const toggle = screen.getByRole('switch', MAIL);
      expect(toggle).toBeDisabled();
      expect(toggle).toHaveAccessibleDescription(/first 600 characters of each new mail/);
      fireEvent.click(toggle);
      const rows = [...container.children];
      expect(rows).toHaveLength(2);
      await known();
      expect(toggle.getAttribute('aria-checked')).toBe(String(stored.enabled));
      expect([...container.children]).toEqual(rows);
      expect(fetch).toHaveBeenCalledOnce();
    },
  );

  it('keeps the switch where it was and says so when a save fails', async () => {
    serve({ status: 200, body: OFF }, { status: 500, body: { error: 'mail_alert_failed' } });
    drawRows();
    fireEvent.click(await known());
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't save. Try again.");
    expect(screen.getByRole('switch', MAIL)).not.toBeChecked();
  });

  it('never sends later by itself a consent pressed offline', async () => {
    serve({ status: 200, body: OFF });
    drawRows();
    const toggle = await known();
    goOffline();
    fireEvent.click(toggle);
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't save. Try again.");
    expect(toggle).not.toBeChecked();
    expect(toggle).toBeEnabled();

    const { sent } = serve({ status: 200, body: OFF });
    await act(async () => {
      goOnline();
      await new Promise((resolve) => {
        setTimeout(resolve, 50);
      });
    });
    expect(sent).toEqual([]);
    expect(toggle).not.toBeChecked();
  });

  it('holds the switch while its save is in flight', async () => {
    const release = holdTheSave();
    drawRows();
    const toggle = await known();
    fireEvent.click(toggle);
    await waitFor(() => {
      expect(toggle).toBeDisabled();
    });
    release({ ...OFF, enabled: true });
    await waitFor(() => {
      expect(screen.getByRole('switch', MAIL)).toBeChecked();
    });
    expect(screen.getByRole('switch', MAIL)).toBeEnabled();
  });
});

describe('MailAlertsPage', () => {
  it('says while the alerts are off that they are, with the way to their switch', async () => {
    const open = vi.fn();
    serve({ status: 200, body: OFF });
    const { unmount } = drawPage(open);
    expect(await screen.findByText('The important mail alerts are off.')).toBeInTheDocument();
    expect(screen.queryByText(/tells you when one matters/)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Notifications' }));
    expect(open).toHaveBeenCalledOnce();
    unmount();

    serve({ status: 200, body: { ...OFF, enabled: true } });
    drawPage();
    expect(await screen.findByText(/tells you when one matters/)).toBeInTheDocument();
    expect(screen.queryByText('The important mail alerts are off.')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Notifications' })).toBeNull();
  });

  it('counts "Avvisami per…" to 300 and refuses more, with the measured sentence as its hint', async () => {
    await i18n.changeLanguage('it');
    const { sent } = serve({ status: 200, body: OFF });
    drawPage();
    const field = await screen.findByLabelText('Avvisami per…');
    expect(field).toHaveAttribute('placeholder', MEASURED);
    expect(screen.getByText('0 su 300')).toBeInTheDocument();
    fireEvent.change(field, { target: { value: 'è'.repeat(301) } });
    expect(field).toHaveValue('è'.repeat(300));
    expect(screen.getByText('300 su 300')).toBeInTheDocument();
    fireEvent.change(field, { target: { value: '📬'.repeat(301) } });
    expect(field).toHaveValue('📬'.repeat(300));
    fireEvent.change(field, { target: { value: 'clienti urgenti' } });
    fireEvent.click(screen.getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent).toEqual([{ sentence: 'clienti urgenti' }]);
    });
  });

  it('keeps the saved sentence in the box and cannot save what did not change', async () => {
    serve({ status: 200, body: { ...OFF, sentence: 'mail di Monica' } });
    drawPage();
    const field = await screen.findByLabelText('Alert me for…');
    expect(field).toHaveValue('mail di Monica');
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    fireEvent.change(field, { target: { value: '  mail   di\nMonica ' } });
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    // The server drops a control character that is not a space, and splits on U+0085 as on a space.
    fireEvent.change(field, { target: { value: 'mail\u0007 di\u0000 Monica' } });
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    fireEvent.change(field, { target: { value: 'mail\u0085di Monica' } });
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    fireEvent.change(field, { target: { value: 'mail di Monica e Luca' } });
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
  });

  it('keeps the words typed when their save fails, and says so', async () => {
    serve({ status: 200, body: OFF }, { status: 500, body: { error: 'mail_alert_failed' } });
    drawPage();
    const field = await screen.findByLabelText('Alert me for…');
    fireEvent.change(field, { target: { value: 'clienti' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't save. Try again.");
    expect(field).toHaveValue('clienti');
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
  });

  it('stops asking to try again once the words are put back', async () => {
    serve({ status: 200, body: OFF }, { status: 500, body: { error: 'mail_alert_failed' } });
    drawPage();
    const field = await screen.findByLabelText('Alert me for…');
    fireEvent.change(field, { target: { value: 'clienti' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await screen.findByRole('alert');
    fireEvent.change(field, { target: { value: '' } });
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('has the two arms off, each saying what it sends, and writes each alone', async () => {
    const { sent } = serve({ status: 200, body: OFF });
    drawPage();
    const memory = await screen.findByRole('switch', MEMORY);
    const documents = screen.getByRole('switch', DOCUMENTS);
    expect(memory).not.toBeChecked();
    expect(documents).not.toBeChecked();
    expect(memory).toHaveAccessibleDescription(/up to 600 characters of what it finds/);
    expect(documents).toHaveAccessibleDescription(/the mail’s subject/);
    fireEvent.click(documents);
    await waitFor(() => {
      expect(screen.getByRole('switch', DOCUMENTS)).toBeChecked();
    });
    fireEvent.click(screen.getByRole('switch', MEMORY));
    await waitFor(() => {
      expect(sent).toEqual([{ documents: true }, { memory: true }]);
    });
    expect(screen.getByRole('switch', MEMORY)).toBeChecked();
    fireEvent.click(screen.getByRole('switch', DOCUMENTS));
    await waitFor(() => {
      expect(sent).toEqual([{ documents: true }, { memory: true }, { documents: false }]);
    });
  });

  it('reads an arm that is false as off and one that is on as on', async () => {
    serve({ status: 200, body: { ...OFF, enabled: true, memory: true } });
    drawPage();
    expect(await screen.findByRole('switch', MEMORY)).toBeChecked();
    expect(screen.getByRole('switch', DOCUMENTS)).not.toBeChecked();
  });

  it('holds every control while a save is in flight, so a stale answer cannot overwrite a later one', async () => {
    const release = holdTheSave();
    drawPage();
    fireEvent.click(await screen.findByRole('switch', MEMORY));
    await waitFor(() => {
      expect(screen.getByRole('switch', MEMORY)).toBeDisabled();
    });
    expect(screen.getByRole('switch', DOCUMENTS)).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Alert me for…'), { target: { value: 'clienti' } });
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    release({ ...OFF, memory: true });
    await waitFor(() => {
      expect(screen.getByRole('switch', MEMORY)).toBeChecked();
    });
    expect(screen.getByRole('switch', DOCUMENTS)).toBeEnabled();
  });

  it('labels every control and lets the keyboard reach it', async () => {
    serve({ status: 200, body: { ...OFF, sentence: 'clienti' } });
    drawPage();
    const field = await screen.findByLabelText('Alert me for…');
    fireEvent.change(field, { target: { value: 'clienti urgenti' } });
    reachable(field);
    reachable(screen.getByRole('button', { name: 'Save' }));
    reachable(screen.getByRole('switch', MEMORY));
    reachable(screen.getByRole('switch', DOCUMENTS));
  });
});

describe.each([
  ['the switch', drawRows, 'Mail importanti', /il mittente, l’oggetto e i primi 600 caratteri/],
  [
    'the page',
    drawPage,
    'Aggiungi ciò che Aura ricorda del mittente',
    'Gli avvisi delle mail importanti sono spenti.',
  ],
] as const)('%s', (_case, show, name, sentence) => {
  it('draws nothing where there is no database, and offers a retry when it cannot read', async () => {
    serve({ status: 503, body: { error: 'mail_alert_unavailable' } });
    const { container, unmount } = show();
    await waitFor(() => {
      expect(fetch).toHaveBeenCalled();
    });
    await waitFor(() => {
      expect(container).toBeEmptyDOMElement();
    });
    unmount();
    serve({ status: 500, body: { error: 'mail_alert_failed' } });
    show();
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't read your mail alerts.");
    serve({ status: 200, body: OFF });
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => {
      expect(screen.getAllByRole('switch')[0]).toBeEnabled();
    });
  });

  it('speaks Italian', async () => {
    await i18n.changeLanguage('it');
    serve({ status: 200, body: OFF });
    show();
    expect(await screen.findByRole('switch', { name })).not.toBeChecked();
    expect(screen.getByText(sentence)).toBeInTheDocument();
  });
});

describe('the words being typed', () => {
  it.each([
    ['another device saved other words', { status: 200, body: { ...OFF, sentence: 'altro' } }],
    ['the read fails', { status: 500, body: {} }],
  ])('stay when %s', async (_case, later) => {
    serve({ status: 200, body: OFF });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    draw(<MailAlertsPage onOpenNotifications={vi.fn()} />, client);
    const words = await screen.findByRole('textbox', { name: 'Alert me for…' });
    fireEvent.change(words, { target: { value: 'fornitori' } });
    serve(later);
    await act(async () => {
      await client.refetchQueries();
      // The query tells the page on a timer.
      await new Promise((told) => setTimeout(told, 10));
    });
    expect(screen.getByRole('textbox', { name: 'Alert me for…' })).toBe(words);
    expect(words).toHaveValue('fornitori');
  });
});

describe('words typed while their save is on its way', () => {
  it('stay, also when they read like the old ones', async () => {
    const release = holdTheSave();
    drawPage();
    const words = await screen.findByRole('textbox', { name: 'Alert me for…' });
    fireEvent.change(words, { target: { value: 'fornitori' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Save' })).toHaveAttribute('aria-busy', 'true');
    });
    fireEvent.change(words, { target: { value: '' } });
    await act(async () => {
      release({ ...OFF, sentence: 'fornitori' });
      await new Promise((told) => setTimeout(told, 10));
    });
    expect(screen.getByRole('button', { name: 'Save' })).not.toHaveAttribute('aria-busy');
    expect(words).toHaveValue('');
  });
});
