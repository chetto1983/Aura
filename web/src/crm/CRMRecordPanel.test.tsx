import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n/i18n';
import { renderCRM, stubCRM } from '@/test/crmServer';
import { mediaQueryList } from '@/test/mediaQuery';
import { closeRequest, liveWatchers, stubCloseWatcher } from '@/shell/__tests__/closeWatcherStub';

vi.mock('@/components/RichTextEditor', () => import('@/test/richTextStub'));

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

// The record panel beside a list: a record's fields edited in place, its tasks and notes, and the
// delete, each pinned by what reaches /api/crm.

describe('CRMRecordPanel', () => {
  it('edits a field in place and sends only that field', async () => {
    const { sent } = stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    fireEvent.click(await within(panel).findByRole('button', { name: 'Modifica' }));
    fireEvent.change(within(panel).getByLabelText('Qualifica'), { target: { value: 'CFO' } });
    fireEvent.click(within(panel).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent).toEqual([
        {
          method: 'PATCH',
          url: '/api/crm/people/p-1',
          body: { custom_fields: { job_title: 'CFO' } },
        },
      ]);
    });
    expect(await within(panel).findByRole('button', { name: 'Modifica' })).toBeTruthy();
  });

  it('opens the form only once the schema is in, so a save clears no field', async () => {
    let release: () => void = () => undefined;
    const holdSchema = new Promise<void>((resolve) => {
      release = resolve;
    });
    const { sent } = stubCRM({ holdSchema });
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    fireEvent.click(await within(panel).findByRole('button', { name: 'Modifica' }));
    expect(within(panel).queryByRole('form')).toBeNull();
    expect(within(panel).getByRole('status').textContent).toBe('Carico il CRM...');
    act(release);
    const name = await within(panel).findByLabelText('Nome');
    fireEvent.change(name, { target: { value: 'Marco Ferraris Jr' } });
    fireEvent.click(within(panel).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent).toEqual([
        { method: 'PATCH', url: '/api/crm/people/p-1', body: { name: 'Marco Ferraris Jr' } },
      ]);
    });
  });

  it("shows the CRM's own refusal of a save and keeps the form", async () => {
    stubCRM({ writeStatus: 422 });
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Nuovo contatto' }));
    const form = await screen.findByRole('form', { name: 'Nuovo contatto' });
    fireEvent.change(within(form).getByLabelText('Nome'), { target: { value: 'x' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Salva' }));
    expect(await within(form).findByRole('alert')).toHaveProperty(
      'textContent',
      'Il CRM ha rifiutato la richiesta: Il campo nome è obbligatorio.',
    );
    fireEvent.click(within(form).getByRole('button', { name: 'Annulla' }));
    expect(screen.queryByRole('form')).toBeNull();
  });

  it("changes a person's company and adds a second email", async () => {
    const { sent } = stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    fireEvent.click(await within(panel).findByRole('button', { name: 'Modifica' }));
    fireEvent.click(within(panel).getByRole('button', { name: 'Aggiungi' }));
    const emails = within(panel)
      .getAllByRole('textbox')
      .filter((box) => box.getAttribute('type') === 'email');
    const [first, second] = emails;
    const [removeFirst] = within(panel).getAllByRole('button', { name: 'Togli' });
    if (first === undefined || second === undefined || removeFirst === undefined)
      throw new Error('two emails, each with its remove button');
    fireEvent.change(second, { target: { value: 'marco@f.it' } });
    fireEvent.click(removeFirst);
    fireEvent.click(within(panel).getByRole('button', { name: 'Azienda' }));
    fireEvent.click(await screen.findByRole('option', { name: 'Cantine Dal Molin' }));
    fireEvent.click(within(panel).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent[0]?.body).toEqual({
        company_id: 'c-2',
        custom_fields: { emails: ['marco@f.it'] },
      });
    });
  });

  it('edits a deal from its card: its company and amount, and nothing else', async () => {
    const { sent } = stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Trattative' }));
    expect(screen.getByRole('button', { name: 'Nuova trattativa' })).toBeTruthy();
    fireEvent.click(await screen.findByText('Linea di saldatura robotizzata'));
    const panel = await screen.findByRole('complementary', {
      name: 'Linea di saldatura robotizzata',
    });
    fireEvent.click(await within(panel).findByRole('button', { name: 'Modifica' }));
    expect(within(panel).getByRole('button', { name: 'Contatto' }).textContent).toContain(
      'Marco Ferraris',
    );
    fireEvent.click(within(panel).getByRole('button', { name: 'Azienda' }));
    fireEvent.click(await screen.findByRole('option', { name: 'Cantine Dal Molin' }));
    fireEvent.change(within(panel).getByLabelText('Importo'), { target: { value: '190000' } });
    fireEvent.click(within(panel).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent[0]).toEqual({
        method: 'PATCH',
        url: '/api/crm/opportunities/d-1',
        body: { company_id: 'c-2', custom_fields: { amount: 190000 } },
      });
    });
  });

  it("adds a note to a contact, linked to it, beside the contact's own notes", async () => {
    const { urls, sent } = stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    expect(await within(panel).findByText('Chiamata con Marco')).toBeTruthy();
    expect(within(panel).getByText('<p>Vuole il preventivo</p>')).toBeTruthy();
    expect(within(panel).getByText('5 dic 2026 · carla@aura.test')).toBeTruthy();
    const notes = urls.find((url) => url.startsWith('/api/crm/notes?')) ?? '';
    expect(new URL(notes, 'http://x').searchParams.get('filter')).toBe(
      JSON.stringify({ people: { $in: ['p-1'] } }),
    );
    expect(new URL(notes, 'http://x').searchParams.get('include')).toBe('creator');
    fireEvent.click(within(panel).getByRole('button', { name: 'Aggiungi una nota' }));
    expect(await within(panel).findByText('Nuova nota')).toBeTruthy();
    fireEvent.change(within(panel).getByLabelText('Titolo'), {
      target: { value: 'Visita in officina' },
    });
    fireEvent.change(within(panel).getByLabelText('Testo'), {
      target: { value: '<p>Ordine a gennaio</p>' },
    });
    fireEvent.click(within(panel).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent[0]).toEqual({
        method: 'POST',
        url: '/api/crm/notes',
        body: {
          title: 'Visita in officina',
          custom_fields: { body: '<p>Ordine a gennaio</p>' },
          people_ids: ['p-1'],
        },
      });
    });
    expect(await within(panel).findByRole('button', { name: 'Aggiungi una nota' })).toBeTruthy();
  });

  it("names a note's image, and edits its title without sending a body it would lose", async () => {
    const image = {
      id: 'n-2',
      attributes: {
        title: 'Logo aziendale',
        created_at: '2026-12-06T08:00:00.000000Z',
        updated_at: '2026-12-06T08:00:00.000000Z',
        custom_fields: {
          body: '<p><img data-id="f-1" src="/media/f-1/logo.png?signature=x" alt="logo.png"> visto</p>',
        },
      },
    };
    const { sent } = stubCRM({ notes: [image] });
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    expect(await within(panel).findByText('<p>🖼 logo.png visto</p>')).toBeTruthy();
    fireEvent.click(within(panel).getByRole('button', { name: 'Logo aziendale' }));
    const form = await within(panel).findByRole('form', { name: 'Modifica' });
    expect(within(form).getByRole('note').textContent).toContain("chiedi all'agente");
    expect(within(form).queryByRole('textbox', { name: 'Testo' })).toBeNull();
    fireEvent.change(within(form).getByLabelText('Titolo'), { target: { value: 'Logo' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent).toEqual([
        { method: 'PATCH', url: '/api/crm/notes/n-2', body: { title: 'Logo' } },
      ]);
    });
  });

  it("changes a task's status in place, and edits its title alone", async () => {
    const { sent } = stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    expect(await within(panel).findByText('Scadenza 11 dic 2026')).toBeTruthy();
    fireEvent.click(within(panel).getByRole('combobox', { name: 'Stato di Richiamare Marco' }));
    fireEvent.click(await screen.findByRole('option', { name: 'Completata' }));
    await waitFor(() => {
      expect(sent[0]).toEqual({
        method: 'PATCH',
        url: '/api/crm/tasks/t-1',
        body: { custom_fields: { status: 'done' } },
      });
    });
    fireEvent.click(within(panel).getByRole('button', { name: 'Richiamare Marco' }));
    fireEvent.change(await within(panel).findByLabelText('Titolo'), {
      target: { value: 'Richiamare Marco lunedì' },
    });
    fireEvent.click(within(panel).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent[1]).toEqual({
        method: 'PATCH',
        url: '/api/crm/tasks/t-1',
        body: { title: 'Richiamare Marco lunedì' },
      });
    });
  });

  it('deletes a contact after one confirmation naming it, and closes its panel', async () => {
    const { sent, urls } = stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    fireEvent.click(await within(panel).findByRole('button', { name: 'Modifica' }));
    fireEvent.click(within(panel).getByRole('button', { name: 'Elimina' }));
    const dialog = await screen.findByRole('alertdialog', { name: 'Eliminare «Marco Ferraris»?' });
    expect(sent).toEqual([]);
    fireEvent.click(within(dialog).getByRole('button', { name: 'Elimina' }));
    await waitFor(() => {
      expect(screen.queryByRole('complementary', { name: 'Marco Ferraris' })).toBeNull();
    });
    expect(sent).toEqual([{ method: 'DELETE', url: '/api/crm/people/p-1', body: null }]);
    // The deleted record is not asked for again.
    expect(urls.filter((url) => url.startsWith('/api/crm/people/p-1?')).length).toBe(1);
  });

  it('keeps the record and says why when the CRM refuses the delete', async () => {
    const { sent } = stubCRM({ writeStatus: 422 });
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    fireEvent.click(await within(panel).findByRole('button', { name: 'Modifica' }));
    fireEvent.click(within(panel).getByRole('button', { name: 'Elimina' }));
    const dialog = await screen.findByRole('alertdialog');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Elimina' }));
    expect(await within(dialog).findByRole('alert')).toHaveProperty(
      'textContent',
      'Il CRM ha rifiutato la richiesta: Il campo nome è obbligatorio.',
    );
    expect(sent).toHaveLength(1);
    fireEvent.click(within(dialog).getByRole('button', { name: 'Annulla' }));
    expect(await screen.findByRole('complementary', { name: 'Marco Ferraris' })).toBeTruthy();
  });

  it("deletes a note from the contact's panel, and stays on the contact", async () => {
    const { sent } = stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    fireEvent.click(await within(panel).findByRole('button', { name: 'Chiamata con Marco' }));
    fireEvent.click(await within(panel).findByRole('button', { name: 'Elimina' }));
    const dialog = await screen.findByRole('alertdialog', {
      name: 'Eliminare «Chiamata con Marco»?',
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Elimina' }));
    await waitFor(() => {
      expect(sent).toEqual([{ method: 'DELETE', url: '/api/crm/notes/n-1', body: null }]);
    });
    expect(await within(panel).findByRole('button', { name: 'Aggiungi una nota' })).toBeTruthy();
    expect(screen.getByRole('complementary', { name: 'Marco Ferraris' })).toBeTruthy();
  });

  it('offers "Aggiungi persona" on a company, even with no people, and not on a person', async () => {
    stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const person = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    await within(person).findByRole('button', { name: 'Aggiungi una nota' });
    expect(within(person).queryByRole('button', { name: 'Aggiungi persona' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Aziende' }));
    fireEvent.click(await screen.findByText('Cantine Dal Molin'));
    const company = await screen.findByRole('complementary', { name: 'Cantine Dal Molin' });
    expect(await within(company).findByRole('button', { name: 'Aggiungi persona' })).toBeTruthy();
    expect(within(company).getByText('Ancora nessuna persona.')).toBeTruthy();
  });

  it('adds a person to the company shown, and comes back to the company', async () => {
    const { sent } = stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const person = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    fireEvent.click(
      await within(person).findByRole('button', { name: 'Officine Meccaniche Ferraris' }),
    );
    const panel = await screen.findByRole('complementary', {
      name: 'Officine Meccaniche Ferraris',
    });
    fireEvent.click(await within(panel).findByRole('button', { name: 'Aggiungi persona' }));
    const form = await within(panel).findByRole('form', { name: 'Nuovo contatto' });
    expect(within(form).getByRole('button', { name: 'Azienda' }).textContent).toContain(
      'Officine Meccaniche Ferraris',
    );
    fireEvent.change(within(form).getByLabelText('Nome'), { target: { value: 'Laura Bianchi' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent).toEqual([
        {
          method: 'POST',
          url: '/api/crm/people',
          body: { name: 'Laura Bianchi', company_id: 'c-1' },
        },
      ]);
    });
    expect(await within(panel).findByRole('button', { name: 'Aggiungi persona' })).toBeTruthy();
    expect(
      screen.getByRole('complementary', { name: 'Officine Meccaniche Ferraris' }),
    ).toBeTruthy();
  });

  it('sends nothing when the new person is cancelled', async () => {
    const { sent } = stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const person = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    fireEvent.click(
      await within(person).findByRole('button', { name: 'Officine Meccaniche Ferraris' }),
    );
    const panel = await screen.findByRole('complementary', {
      name: 'Officine Meccaniche Ferraris',
    });
    fireEvent.click(await within(panel).findByRole('button', { name: 'Aggiungi persona' }));
    const form = await within(panel).findByRole('form', { name: 'Nuovo contatto' });
    fireEvent.change(within(form).getByLabelText('Nome'), { target: { value: 'Laura Bianchi' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Annulla' }));
    expect(await within(panel).findByRole('button', { name: 'Marco Ferraris' })).toBeTruthy();
    expect(sent).toEqual([]);
  });

  it('offers no delete on a record not yet created', async () => {
    stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Nuovo contatto' }));
    const form = await screen.findByRole('form', { name: 'Nuovo contatto' });
    expect(within(form).queryByRole('button', { name: 'Elimina' })).toBeNull();
  });
});

// On a phone the panel covers the list, so the system's Back is its X; beside the list it is not.
describe('CRMRecordPanel and the system Back', () => {
  const onAPhone = () => {
    vi.stubGlobal('matchMedia', (query: string) => mediaQueryList(query, true));
    stubCloseWatcher();
  };
  const back = () => {
    act(() => {
      closeRequest();
    });
  };
  const panel = () => document.querySelector('.aura-crm-panel');
  const question = () =>
    screen.queryByRole('alertdialog', { name: 'Scartare quello che hai scritto?' });

  async function newContact(typed = '') {
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Nuovo contatto' }));
    const form = await screen.findByRole('form', { name: 'Nuovo contatto' });
    if (typed !== '')
      fireEvent.change(within(form).getByLabelText('Nome'), { target: { value: typed } });
  }

  async function openRecord() {
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    return screen.findByRole('complementary', { name: 'Marco Ferraris' });
  }

  it('leaves an edit first, then the record', async () => {
    onAPhone();
    stubCRM();
    const record = await openRecord();
    fireEvent.click(await within(record).findByRole('button', { name: 'Modifica' }));
    await within(record).findByRole('form');
    back();
    expect(within(record).queryByRole('form')).toBeNull();
    expect(panel()).not.toBeNull();
    back();
    expect(panel()).toBeNull();
  });

  it('closes a new form nothing was typed in', async () => {
    onAPhone();
    stubCRM();
    await newContact();
    back();
    expect(panel()).toBeNull();
    expect(question()).toBeNull();
  });

  it('asks before a new form with something typed is dropped, by Back, X or Annulla', async () => {
    onAPhone();
    stubCRM();
    await newContact('Anna');
    const keep = () => {
      fireEvent.click(screen.getByRole('button', { name: 'Continua a scrivere' }));
    };
    const name = () => screen.getByLabelText<HTMLInputElement>('Nome').value;

    back();
    expect(question()).not.toBeNull();
    // Back over the question keeps what was typed.
    back();
    expect(question()).toBeNull();
    expect(name()).toBe('Anna');

    fireEvent.click(screen.getByRole('button', { name: 'Chiudi' }));
    keep();
    expect(name()).toBe('Anna');

    fireEvent.click(screen.getByRole('button', { name: 'Annulla' }));
    expect(question()).not.toBeNull();
    keep();
    expect(name()).toBe('Anna');

    back();
    fireEvent.click(screen.getByRole('button', { name: 'Scarta' }));
    expect(panel()).toBeNull();
    expect(liveWatchers()).toHaveLength(0);
  });

  it('asks before a new task with a title is dropped, and stays on the record', async () => {
    onAPhone();
    stubCRM();
    const record = await openRecord();
    fireEvent.click(await within(record).findByRole('button', { name: "Aggiungi un'attività" }));
    const title = await within(record).findByLabelText('Titolo');
    fireEvent.change(title, { target: { value: 'Richiamare' } });
    back();
    fireEvent.click(screen.getByRole('button', { name: 'Scarta' }));
    expect(within(record).queryByRole('form')).toBeNull();
    expect(panel()).not.toBeNull();
  });

  it('asks before the company link drops a task being typed', async () => {
    onAPhone();
    stubCRM();
    const record = await openRecord();
    fireEvent.click(await within(record).findByRole('button', { name: "Aggiungi un'attività" }));
    const title = await within(record).findByLabelText<HTMLInputElement>('Titolo');
    fireEvent.change(title, { target: { value: 'Richiamare' } });
    const link = () => {
      fireEvent.click(within(record).getByRole('button', { name: 'Officine Meccaniche Ferraris' }));
    };
    link();
    fireEvent.click(screen.getByRole('button', { name: 'Continua a scrivere' }));
    expect(title.value).toBe('Richiamare');
    link();
    fireEvent.click(screen.getByRole('button', { name: 'Scarta' }));
    expect(
      await screen.findByRole('complementary', { name: 'Officine Meccaniche Ferraris' }),
    ).toBeTruthy();
  });

  it('asks before a changed edit of a record is dropped, by Back, X or Annulla', async () => {
    onAPhone();
    stubCRM();
    const record = await openRecord();
    fireEvent.click(await within(record).findByRole('button', { name: 'Modifica' }));
    const role = await within(record).findByLabelText<HTMLInputElement>('Qualifica');
    fireEvent.change(role, { target: { value: 'CFO' } });
    const keep = () => {
      fireEvent.click(screen.getByRole('button', { name: 'Continua a scrivere' }));
    };

    for (const way of [
      back,
      () => fireEvent.click(screen.getByRole('button', { name: 'Chiudi' })),
      () => fireEvent.click(screen.getByRole('button', { name: 'Annulla' })),
    ]) {
      act(() => {
        way();
      });
      expect(question()).not.toBeNull();
      keep();
      expect(role.value).toBe('CFO');
    }

    back();
    fireEvent.click(screen.getByRole('button', { name: 'Scarta' }));
    expect(within(record).queryByRole('form')).toBeNull();
    expect(panel()).not.toBeNull();
  });

  it('leaves Back and X alone beside the list', async () => {
    stubCloseWatcher();
    stubCRM();
    await newContact('Anna');
    expect(liveWatchers()).toHaveLength(0);
    fireEvent.click(screen.getByRole('button', { name: 'Chiudi' }));
    expect(panel()).toBeNull();
    expect(question()).toBeNull();
  });
});
