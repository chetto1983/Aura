import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../../i18n/i18n';
import { MailAlertSection } from '../MailAlertSection';

// The server is fetch itself: what the section reads and what it sends are the wire's own words.

interface Answer {
  readonly status: number;
  readonly body: unknown;
}

const OFF = { enabled: false, sentence: '', memory: false, documents: false };
const MEASURED =
  'Avvisami per le mail di clienti, colleghi e persone con cui sto trattando qualcosa, e per scadenze o problemi che richiedono una mia azione.';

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

function draw() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MailAlertSection />
    </QueryClientProvider>,
  );
}

function reachable(element: HTMLElement) {
  element.focus();
  expect(document.activeElement).toBe(element);
}

describe('MailAlertSection', () => {
  afterEach(async () => {
    vi.unstubAllGlobals();
    await i18n.changeLanguage('en');
  });

  it('is off until the person turns it on, and the switch reads and writes enabled', async () => {
    const { sent } = serve({ status: 200, body: OFF });
    draw();
    const toggle = await screen.findByRole('switch', { name: 'Alert me about important mail' });
    expect(toggle).not.toBeChecked();
    fireEvent.click(toggle);
    await waitFor(() => {
      expect(screen.getByRole('switch', { name: 'Alert me about important mail' })).toBeChecked();
    });
    expect(sent).toEqual([{ enabled: true }]);
    fireEvent.click(screen.getByRole('switch', { name: 'Alert me about important mail' }));
    await waitFor(() => {
      expect(sent).toEqual([{ enabled: true }, { enabled: false }]);
    });
    await waitFor(() => {
      expect(
        screen.getByRole('switch', { name: 'Alert me about important mail' }),
      ).not.toBeChecked();
    });
  });

  it('says under the switch what is sent, and to which route', async () => {
    serve({ status: 200, body: OFF });
    draw();
    const toggle = await screen.findByRole('switch', { name: 'Alert me about important mail' });
    const consent = screen.getByText(/sender, the subject and the first 600 characters/);
    expect(consent).toHaveTextContent("decision model's route");
    expect(toggle).toHaveAccessibleDescription(consent.textContent ?? '');
  });

  it('counts "Avvisami per…" to 300 and refuses more, with the measured sentence as its hint', async () => {
    await i18n.changeLanguage('it');
    const { sent } = serve({ status: 200, body: OFF });
    draw();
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
    draw();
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

  it('has the two arms off, each saying what it sends, and writes each alone', async () => {
    const { sent } = serve({ status: 200, body: OFF });
    draw();
    const memory = await screen.findByRole('switch', {
      name: 'Add what Aura remembers about the sender',
    });
    const documents = screen.getByRole('switch', { name: 'Add your documents' });
    expect(memory).not.toBeChecked();
    expect(documents).not.toBeChecked();
    expect(memory).toHaveAccessibleDescription(/up to 600 characters of what it finds/);
    expect(documents).toHaveAccessibleDescription(/the mail’s subject/);
    fireEvent.click(documents);
    await waitFor(() => {
      expect(screen.getByRole('switch', { name: 'Add your documents' })).toBeChecked();
    });
    fireEvent.click(
      screen.getByRole('switch', { name: 'Add what Aura remembers about the sender' }),
    );
    await waitFor(() => {
      expect(sent).toEqual([{ documents: true }, { memory: true }]);
    });
    expect(
      screen.getByRole('switch', { name: 'Add what Aura remembers about the sender' }),
    ).toBeChecked();
    fireEvent.click(screen.getByRole('switch', { name: 'Add your documents' }));
    await waitFor(() => {
      expect(sent).toEqual([{ documents: true }, { memory: true }, { documents: false }]);
    });
  });

  it('reads an arm that is false as off and one that is on as on', async () => {
    serve({ status: 200, body: { ...OFF, enabled: true, memory: true } });
    draw();
    expect(
      await screen.findByRole('switch', { name: 'Add what Aura remembers about the sender' }),
    ).toBeChecked();
    expect(screen.getByRole('switch', { name: 'Add your documents' })).not.toBeChecked();
    expect(screen.getByRole('switch', { name: 'Alert me about important mail' })).toBeChecked();
  });

  it('keeps the switch where it was and says so when a save fails', async () => {
    serve({ status: 200, body: OFF }, { status: 500, body: { error: 'mail_alert_failed' } });
    draw();
    fireEvent.click(await screen.findByRole('switch', { name: 'Alert me about important mail' }));
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't save. Try again.");
    expect(screen.getByRole('switch', { name: 'Alert me about important mail' })).not.toBeChecked();
  });

  it('holds every control while a save is in flight, so a stale answer cannot overwrite a later one', async () => {
    let release: (answer: Response) => void = () => undefined;
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'PUT') {
          return new Promise<Response>((resolve) => {
            release = resolve;
          });
        }
        return Promise.resolve(new Response(JSON.stringify(OFF), { status: 200 }));
      }),
    );
    draw();
    const toggle = await screen.findByRole('switch', { name: 'Alert me about important mail' });
    fireEvent.click(toggle);
    await waitFor(() => {
      expect(toggle).toBeDisabled();
    });
    expect(screen.getByRole('switch', { name: 'Add your documents' })).toBeDisabled();
    expect(
      screen.getByRole('switch', { name: 'Add what Aura remembers about the sender' }),
    ).toBeDisabled();
    release(new Response(JSON.stringify({ ...OFF, enabled: true }), { status: 200 }));
    await waitFor(() => {
      expect(screen.getByRole('switch', { name: 'Alert me about important mail' })).toBeChecked();
    });
    expect(screen.getByRole('switch', { name: 'Alert me about important mail' })).toBeEnabled();
  });

  it('draws nothing where there is no database, and offers a retry when it cannot read', async () => {
    serve({ status: 503, body: { error: 'mail_alert_unavailable' } });
    const { container, unmount } = draw();
    await waitFor(() => {
      expect(container).toBeEmptyDOMElement();
    });
    unmount();
    vi.unstubAllGlobals();
    serve({ status: 500, body: { error: 'mail_alert_failed' } });
    draw();
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't read your mail alerts.");
    vi.unstubAllGlobals();
    serve({ status: 200, body: OFF });
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(
      await screen.findByRole('switch', { name: 'Alert me about important mail' }),
    ).toBeInTheDocument();
  });

  it('labels every control and lets the keyboard reach it', async () => {
    serve({ status: 200, body: { ...OFF, sentence: 'clienti' } });
    draw();
    const field = await screen.findByLabelText('Alert me for…');
    fireEvent.change(field, { target: { value: 'clienti urgenti' } });
    reachable(screen.getByRole('switch', { name: 'Alert me about important mail' }));
    reachable(field);
    reachable(screen.getByRole('button', { name: 'Save' }));
    reachable(screen.getByRole('switch', { name: 'Add what Aura remembers about the sender' }));
    reachable(screen.getByRole('switch', { name: 'Add your documents' }));
  });

  it('speaks Italian', async () => {
    await i18n.changeLanguage('it');
    serve({ status: 200, body: OFF });
    draw();
    expect(
      await screen.findByRole('switch', { name: 'Avvisami delle mail importanti' }),
    ).not.toBeChecked();
    expect(screen.getByText(/il mittente, l’oggetto e i primi 600 caratteri/)).toBeInTheDocument();
    expect(
      screen.getByRole('switch', { name: 'Aggiungi ciò che Aura ricorda del mittente' }),
    ).toBeInTheDocument();
    expect(screen.getByRole('switch', { name: 'Aggiungi i tuoi documenti' })).toBeInTheDocument();
  });
});
