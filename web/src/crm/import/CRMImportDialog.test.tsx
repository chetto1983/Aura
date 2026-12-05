import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { CRMSchema } from '../crmApi';
import { CRMImportDialog } from './CRMImportDialog';
import i18n from '@/i18n/i18n';

const SCHEMA: CRMSchema = {
  custom_fields: {
    emails: { name: 'Email', type: 'email' },
    job_title: { name: 'Qualifica', type: 'text' },
  },
};

const FILE = [
  'Nome;E-mail;Ruolo',
  'Marco Ferraris;m.ferraris@ferraris-om.it;CFO',
  'Laura Bianchi;laura@bianchi.it;Acquisti',
  ';senza@nome.it;',
].join('\r\n');

/** The upsert answers 201 for the first row and 422 for the second, as the route does. */
function stubUpsert() {
  const sent: unknown[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
      sent.push(JSON.parse(typeof init?.body === 'string' ? init.body : 'null'));
      const refused = sent.length === 2;
      return Promise.resolve(
        new Response(
          JSON.stringify(
            refused
              ? { error: 'crm_refused', message: 'Il valore è già assegnato a un altro record.' }
              : { data: { id: 'p' } },
          ),
          { status: refused ? 422 : 201 },
        ),
      );
    }),
  );
  return sent;
}

function renderDialog() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <CRMImportDialog entity="people" schema={SCHEMA} />
    </QueryClientProvider>,
  );
}

function choose(content: string, name = 'contatti.csv') {
  const input = screen.getByLabelText('File CSV');
  fireEvent.change(input, { target: { files: [new File([content], name, { type: 'text/csv' })] } });
}

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('CRMImportDialog', () => {
  it('maps the file, imports the rows it can, and says what happened to each', async () => {
    const sent = stubUpsert();
    renderDialog();
    fireEvent.click(screen.getByRole('button', { name: 'Importa' }));
    choose(FILE);
    const dialog = await screen.findByRole('dialog');
    // The Italian headers are mapped without the person touching them.
    expect(
      (await within(dialog).findByRole('combobox', { name: 'Importata come: Nome' })).textContent,
    ).toBe('Nome');
    expect(
      within(dialog).getByRole('combobox', { name: 'Importata come: E-mail' }).textContent,
    ).toBe('Email');
    expect(within(dialog).getByText('2 righe pronte')).toBeTruthy();
    expect(within(dialog).getByText('Riga 4: senza nome', { exact: false })).toBeTruthy();

    fireEvent.click(within(dialog).getByRole('button', { name: 'Importa 2 righe' }));
    expect(await within(dialog).findByText('Aggiunti: 1')).toBeTruthy();
    expect(within(dialog).getByText('Non importati: 2')).toBeTruthy();
    expect(within(dialog).getByText(/Riga 3: Il valore è già assegnato/)).toBeTruthy();
    expect(sent).toEqual([
      {
        match: 'm.ferraris@ferraris-om.it',
        name: 'Marco Ferraris',
        custom_fields: { emails: ['m.ferraris@ferraris-om.it'], job_title: 'CFO' },
      },
      {
        match: 'laura@bianchi.it',
        name: 'Laura Bianchi',
        custom_fields: { emails: ['laura@bianchi.it'], job_title: 'Acquisti' },
      },
    ]);
  });

  it('hands back the rows it did not import, each with why', async () => {
    stubUpsert();
    const blobs: Blob[] = [];
    vi.stubGlobal(
      'URL',
      Object.assign(URL, {
        createObjectURL: (blob: Blob) => {
          blobs.push(blob);
          return 'blob:x';
        },
        revokeObjectURL: () => undefined,
      }),
    );
    const names: string[] = [];
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      names.push(this.download);
    });
    renderDialog();
    fireEvent.click(screen.getByRole('button', { name: 'Importa' }));
    choose(FILE);
    fireEvent.click(await screen.findByRole('button', { name: 'Importa 2 righe' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Scarica le righe non importate' }));
    const [blob] = blobs;
    if (blob === undefined) throw new Error('no file handed to the browser');
    expect((await blob.text()).split('\r\n')).toEqual([
      'Nome;E-mail;Ruolo;Errore',
      'Laura Bianchi;laura@bianchi.it;Acquisti;Il valore è già assegnato a un altro record.',
      ';senza@nome.it;;senza nome',
      '',
    ]);
    expect(names[0]).toMatch(/^contatti-non-importate-\d{4}-\d{2}-\d{2}\.csv$/);
    click.mockRestore();
  });

  it('goes back to choose another file, and stops a running import where it is', async () => {
    // The CRM never answers until the import is stopped.
    vi.stubGlobal(
      'fetch',
      vi.fn(
        (_input: RequestInfo | URL, init?: RequestInit) =>
          new Promise<Response>((_resolve, reject) => {
            init?.signal?.addEventListener('abort', () => {
              reject(new DOMException('aborted', 'AbortError'));
            });
          }),
      ),
    );
    renderDialog();
    fireEvent.click(screen.getByRole('button', { name: 'Importa' }));
    choose(FILE);
    fireEvent.click(await screen.findByRole('button', { name: 'Indietro' }));
    expect(screen.getByLabelText('File CSV')).toBeTruthy();
    choose(FILE);
    fireEvent.click(await screen.findByRole('button', { name: 'Importa 2 righe' }));
    expect(await screen.findByText('Importazione: 0 di 3')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Interrompi' }));
    expect(await screen.findByText('Aggiunti: 0')).toBeTruthy();
    expect(screen.getByText('Interrotto: le righe dopo la 2 non sono state inviate.')).toBeTruthy();
    expect(screen.getByText('Riga 2: interrotto')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Chiudi' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
  });

  it('asks for a name column before it imports', async () => {
    stubUpsert();
    renderDialog();
    fireEvent.click(screen.getByRole('button', { name: 'Importa' }));
    choose('Email\r\na@b.it\r\n');
    expect(await screen.findByText('Assegna una colonna a Nome per importare.')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Importa 0 righe' }).hasAttribute('disabled')).toBe(
      true,
    );
  });

  it('refuses an empty file and one past its size bound', async () => {
    renderDialog();
    fireEvent.click(screen.getByRole('button', { name: 'Importa' }));
    choose('Nome\r\n');
    expect(await screen.findByText('Il file non ha righe.')).toBeTruthy();
    choose('x'.repeat(5 * 1024 * 1024 + 1));
    await waitFor(() => {
      expect(screen.getByText('Il file supera i 5 MB.')).toBeTruthy();
    });
  });
});
