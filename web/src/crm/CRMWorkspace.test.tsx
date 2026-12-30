import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { SEARCH_DELAY_MS } from './useSettled';
import i18n from '@/i18n/i18n';
import { renderCRM, stubCRM } from '@/test/crmServer';
import { mediaQueryList } from '@/test/mediaQuery';
import { closeRequest, stubCloseWatcher } from '@/shell/__tests__/closeWatcherStub';

vi.mock('@/components/RichTextEditor', () => import('@/test/richTextStub'));

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('CRMWorkspace', () => {
  it('opens on the overview, and reads no list until one is chosen', async () => {
    const { urls } = stubCRM();
    renderCRM({ landing: true });
    expect(await screen.findByRole('button', { name: 'Contatti 9' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Panoramica' }).getAttribute('aria-current')).toBe(
      'page',
    );
    expect(urls.some((url) => new URL(url, 'http://x').pathname === '/api/crm/people')).toBe(false);
  });

  it('lists the contacts with their company, and opens one beside the list', async () => {
    stubCRM();
    renderCRM();
    const cell = await screen.findByText('Marco Ferraris');
    expect(
      screen.getByText('Amministratore delegato presso Officine Meccaniche Ferraris'),
    ).toBeTruthy();
    expect(screen.getByText('1 record')).toBeTruthy();
    fireEvent.click(cell);
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    expect(await within(panel).findByText('Amministratore delegato')).toBeTruthy();
    expect(within(panel).getByText('Qualifica')).toBeTruthy();
    fireEvent.click(within(panel).getByRole('button', { name: 'Chiudi' }));
    expect(screen.queryByRole('complementary', { name: 'Marco Ferraris' })).toBeNull();
  });

  it('sends the search to the server and says when nothing matches', async () => {
    const { urls } = stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.change(screen.getByPlaceholderText('Cerca per nome'), {
      target: { value: 'Nessuno' },
    });
    expect(await screen.findByText('Nessun record corrisponde a "Nessuno".')).toBeTruthy();
    expect(urls.some((url) => url.includes('q=Nessuno'))).toBe(true);
  });

  it('shows the deals by the schema stages, each with the count and total the CRM gives', async () => {
    stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Trattative' }));
    expect(await screen.findByText('Linea di saldatura robotizzata')).toBeTruthy();
    // An empty stage still says 0; one deal is loaded where Relaticle counts four.
    const header = { normalizer: (text: string) => text };
    expect(await screen.findByText('Prospezione\n0 trattative · 0', header)).toBeTruthy();
    expect(screen.getByText('Negoziazione/Revisione\n4 trattative · 500.000', header)).toBeTruthy();
    fireEvent.click(screen.getByText('Linea di saldatura robotizzata'));
    const panel = await screen.findByRole('complementary', {
      name: 'Linea di saldatura robotizzata',
    });
    expect(await within(panel).findByText('Negoziazione/Revisione')).toBeTruthy();
    expect(within(panel).getByText('185.000')).toBeTruthy();
  });

  it('switches the deals to a list', async () => {
    stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Trattative' }));
    await screen.findByText('Linea di saldatura robotizzata');
    fireEvent.click(screen.getByRole('radio', { name: 'Elenco' }));
    // The sidebar names the stage too: the column is the grid's.
    const grid = await waitFor(() => {
      const found = document.querySelector<HTMLElement>('.aura-crm-grid');
      if (found === null) throw new Error('the list is not shown yet');
      return found;
    });
    expect(await within(grid).findByText('Fase')).toBeTruthy();
    expect(screen.getByPlaceholderText('Cerca per nome')).toBeTruthy();
  });

  it('says the CRM is missing instead of showing an empty one', async () => {
    stubCRM({ listStatus: 503 });
    renderCRM();
    expect(await screen.findByRole('alert')).toHaveProperty(
      'textContent',
      'Il CRM del team non è installato o non è avviato.',
    );
    await waitFor(() => {
      expect(screen.queryByText('Ancora nessun record.')).toBeNull();
    });
  });

  it('says the schema did not load, in the panel too, and reads it again on Riprova', async () => {
    stubCRM({ failSchema: true });
    renderCRM();
    await screen.findByText('Marco Ferraris');
    const reason = (await screen.findByRole('alert')).textContent;
    fireEvent.click(screen.getByRole('button', { name: 'Nuovo contatto' }));
    const panel = await screen.findByRole('complementary', { name: 'Nuovo contatto' });
    expect(within(panel).getByRole('alert').textContent).toBe(reason);
    fireEvent.click(screen.getByRole('button', { name: 'Riprova' }));
    expect(await within(panel).findByRole('form', { name: 'Nuovo contatto' })).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('creates a contact from the toolbar and opens it', async () => {
    const { sent } = stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Nuovo contatto' }));
    const form = await screen.findByRole('form', { name: 'Nuovo contatto' });
    const save = within(form).getByRole('button', { name: 'Salva' });
    expect(save).toHaveProperty('disabled', true);
    fireEvent.change(within(form).getByLabelText('Nome'), { target: { value: ' Laura Bianchi ' } });
    fireEvent.change(within(form).getByLabelText('Email'), { target: { value: 'l@b.it' } });
    fireEvent.click(save);
    await waitFor(() => {
      expect(sent[0]).toEqual({
        method: 'POST',
        url: '/api/crm/people',
        body: { name: 'Laura Bianchi', custom_fields: { emails: ['l@b.it'] } },
      });
    });
    expect(await screen.findByRole('complementary', { name: 'Marco Ferraris' })).toBeTruthy();
  });

  it('filters by last activity and by a yes/no field, and takes the filters off', async () => {
    const { urls } = stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Oggi' }));
    await waitFor(() => {
      expect(urls.at(-1)).toContain(`filter=${encodeURIComponent('{"updated_at":{"$gte":')}`);
    });
    fireEvent.click(screen.getByRole('button', { name: 'Aziende' }));
    fireEvent.click(await screen.findByRole('button', { name: 'ICP' }));
    await waitFor(() => {
      expect(urls.at(-1)).toContain(
        `filter=${encodeURIComponent('{"custom_fields":{"icp":{"$eq":true}}}')}`,
      );
    });
    expect(urls.at(-1)).toContain('sort=name');
    fireEvent.click(screen.getByRole('button', { name: 'Togli i filtri' }));
    await waitFor(() => {
      expect(urls.at(-1)).not.toContain('filter=');
    });
  });

  it('opens the filters over the list on a phone, and gives the list back', async () => {
    stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    const toggle = screen.getByRole('button', { name: 'Filtri' });
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(toggle);
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    fireEvent.click(screen.getByRole('button', { name: "Mostra l'elenco" }));
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
  });

  it("filters the deals' list by any of the stages picked", async () => {
    const { urls } = stubCRM();
    renderCRM();
    fireEvent.click(screen.getByRole('button', { name: 'Trattative' }));
    fireEvent.click(await screen.findByRole('radio', { name: 'Elenco' }));
    const stages = await screen.findByRole('region', { name: 'Fase' });
    fireEvent.click(within(stages).getByRole('button', { name: 'Negoziazione/Revisione' }));
    expect(await screen.findByText('Linea di saldatura robotizzata')).toBeTruthy();
    fireEvent.click(within(stages).getByRole('button', { name: 'Prospezione' }));
    await waitFor(() => {
      expect(urls.at(-1)).toContain(
        `filter=${encodeURIComponent('{"custom_fields":{"stage":{"$in":["neg","pro"]}}}')}`,
      );
    });
    expect(
      within(stages).getByRole('button', { name: 'Prospezione' }).getAttribute('aria-pressed'),
    ).toBe('true');
  });

  it("gives a new company to its writer, and lists the reader's own companies", async () => {
    const { urls, sent } = stubCRM();
    renderCRM();
    fireEvent.click(screen.getByRole('button', { name: 'Aziende' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Le mie' }));
    await waitFor(() => {
      expect(urls.at(-1)).toContain(
        `filter=${encodeURIComponent('{"accountOwner":{"$in":["u-me"]}}')}`,
      );
    });
    fireEvent.click(screen.getByRole('button', { name: 'Nuova azienda' }));
    const form = await screen.findByRole('form', { name: 'Nuova azienda' });
    expect(within(form).getByText('Responsabile')).toBeTruthy();
    fireEvent.change(within(form).getByLabelText('Nome'), { target: { value: 'Vetri Murano' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent[0]).toEqual({
        method: 'POST',
        url: '/api/crm/companies',
        body: { name: 'Vetri Murano', account_owner_id: 'u-me' },
      });
    });
  });

  it('deletes the records picked, after one confirmation, without opening them', async () => {
    const { sent } = stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('checkbox', { name: 'Seleziona Marco Ferraris' }));
    expect(
      screen
        .getByRole('checkbox', { name: 'Seleziona i record di questa pagina' })
        .getAttribute('aria-checked'),
    ).toBe('true');
    expect(screen.queryByRole('complementary', { name: 'Marco Ferraris' })).toBeNull();
    const bar = screen.getByRole('region', { name: '1 selezionato' });
    fireEvent.click(within(bar).getByRole('button', { name: 'Elimina' }));
    const confirm = await screen.findByRole('dialog', { name: 'Eliminare 1 record?' });
    fireEvent.click(within(confirm).getByRole('button', { name: 'Elimina' }));
    await waitFor(() => {
      expect(sent).toEqual([{ method: 'DELETE', url: '/api/crm/people/p-1', body: null }]);
    });
    await waitFor(() => {
      expect(screen.queryByRole('region', { name: '1 selezionato' })).toBeNull();
    });
  });

  // The search's delayed reset also ran as the list opened, and dropped what had been picked
  // meanwhile, with the confirmation open on it.
  it('keeps a record picked as soon as the list opens', async () => {
    stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Seleziona Marco Ferraris' }));
    await act(() => new Promise((resolve) => setTimeout(resolve, SEARCH_DELAY_MS + 50)));
    expect(screen.getByRole('region', { name: '1 selezionato' })).toBeTruthy();
  });

  it('moves the deals picked to a stage', async () => {
    const { sent } = stubCRM();
    renderCRM();
    fireEvent.click(screen.getByRole('button', { name: 'Trattative' }));
    fireEvent.click(await screen.findByRole('radio', { name: 'Elenco' }));
    fireEvent.click(
      await screen.findByRole('checkbox', { name: 'Seleziona Linea di saldatura robotizzata' }),
    );
    const bar = screen.getByRole('region', { name: '1 selezionato' });
    fireEvent.click(within(bar).getByRole('combobox', { name: 'Sposta in fase' }));
    fireEvent.click(await screen.findByRole('option', { name: 'Prospezione' }));
    await waitFor(() => {
      expect(sent).toEqual([
        {
          method: 'PATCH',
          url: expect.stringMatching(/^\/api\/crm\/opportunities\//) as unknown,
          body: { custom_fields: { stage: 'pro' } },
        },
      ]);
    });
  });

  it("opens a person's company from the person, and the person back from the company", async () => {
    stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const person = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    fireEvent.click(
      await within(person).findByRole('button', { name: 'Officine Meccaniche Ferraris' }),
    );
    const company = await screen.findByRole('complementary', {
      name: 'Officine Meccaniche Ferraris',
    });
    expect(await within(company).findByRole('link', { name: 'ferraris-om.it' })).toHaveProperty(
      'href',
      'https://ferraris-om.it/',
    );
    expect(within(company).getByText('Sì')).toBeTruthy();
    fireEvent.click(within(company).getByRole('button', { name: 'Marco Ferraris' }));
    expect(await screen.findByRole('complementary', { name: 'Marco Ferraris' })).toBeTruthy();
  });

  // The link names the release the appliance runs: it stayed on 3.14.1 after 9f8d939f7 moved the pin.
  it("links the CRM's source, as its licence asks, at the release docker/aura-crm pins", async () => {
    const dockerfile = readFileSync(
      resolve(process.cwd(), '../docker/aura-crm/Dockerfile'),
      'utf8',
    );
    const pinned = /^FROM ghcr\.io\/relaticle\/relaticle:([\d.]+)@/m.exec(dockerfile)?.[1];
    expect(pinned).toBeTruthy();
    stubCRM();
    renderCRM();
    expect(await screen.findByRole('link', { name: `Relaticle v${pinned ?? ''}` })).toHaveProperty(
      'href',
      `https://github.com/relaticle/relaticle/tree/v${pinned ?? ''}`,
    );
    expect(screen.getByRole('link', { name: 'modifiche di Aura' })).toBeTruthy();
  });

  it('creates a deal from the pipeline and stays on the pipeline', async () => {
    const { sent } = stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Trattative' }));
    await screen.findByText('Linea di saldatura robotizzata');
    fireEvent.click(screen.getByRole('button', { name: 'Nuova trattativa' }));
    const form = await screen.findByRole('form', { name: 'Nuova trattativa' });
    fireEvent.change(within(form).getByLabelText('Nome'), { target: { value: 'Rinnovo' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent[0]).toMatchObject({ method: 'POST', url: '/api/crm/opportunities' });
    });
    expect(screen.getByRole('radio', { name: 'Pipeline' }).getAttribute('aria-checked')).toBe(
      'true',
    );
  });

  it('exports the list as it is filtered, to a file named for the tab and the day', async () => {
    const { urls } = stubCRM();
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
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Oggi' }));
    fireEvent.click(screen.getByRole('button', { name: 'Esporta' }));
    await waitFor(() => {
      expect(click).toHaveBeenCalled();
    });
    expect(urls.at(-1)).toContain('filter=');
    const [blob] = blobs;
    if (blob === undefined) throw new Error('no file handed to the browser');
    const csv = await blob.text();
    // Blob.text() decodes UTF-8 and drops the BOM, which the export's own test pins.
    expect(csv.split('\r\n')[0]).toBe('Nome;Azienda;Qualifica;Email;Aggiunto;Ultima attività');
    expect(names[0]).toMatch(/^contatti-\d{4}-\d{2}-\d{2}\.csv$/);
    click.mockRestore();
  });

  it('says why an export failed', async () => {
    stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    stubCRM({ listStatus: 503 });
    fireEvent.click(screen.getByRole('button', { name: 'Esporta' }));
    expect(
      await screen.findByText('Il CRM del team non è installato o non è avviato.'),
    ).toBeTruthy();
  });
});

// On a phone the filters cover the list: the system's Back is their toggle.
it('closes the filters that cover the list on a phone, on the system Back', async () => {
  vi.stubGlobal('matchMedia', (query: string) => mediaQueryList(query, true));
  stubCloseWatcher();
  stubCRM();
  renderCRM();
  await screen.findByText('Marco Ferraris');
  const toggle = screen.getByRole('button', { name: 'Filtri' });
  fireEvent.click(toggle);
  expect(toggle.getAttribute('aria-expanded')).toBe('true');
  act(() => {
    closeRequest();
  });
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
});
