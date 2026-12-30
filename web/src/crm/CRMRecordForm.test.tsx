import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { CRMRecord, CRMSchema } from './crmApi';
import { startForm } from './crmForm';
import { CRMRecordForm } from './CRMRecordForm';
import i18n from '@/i18n/i18n';

vi.mock('@/components/RichTextEditor', () => import('@/test/richTextStub'));

const SCHEMA: CRMSchema = {
  custom_fields: {
    job_title: { name: 'Qualifica', type: 'text' },
    profile: { name: 'Profilo', type: 'rich-editor' },
  },
};

function person(profile: string): CRMRecord {
  return {
    id: 'p-1',
    attributes: {
      name: 'Marco Ferraris',
      created_at: '2026-12-06T08:00:00.000000Z',
      updated_at: '2026-12-06T08:00:00.000000Z',
      custom_fields: { job_title: 'CEO', profile },
    },
  };
}

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('CRMRecordForm', () => {
  it('locks a rich field that gains an image while it is edited, and does not write it', async () => {
    const sent: unknown[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
        sent.push(JSON.parse(typeof init?.body === 'string' ? init.body : 'null'));
        return Promise.resolve(new Response(JSON.stringify({ data: person('') })));
      }),
    );
    const client = new QueryClient();
    const form = (record: CRMRecord) => (
      <QueryClientProvider client={client}>
        <CRMRecordForm
          entity="people"
          id="p-1"
          schema={SCHEMA}
          start={startForm('people', record, SCHEMA)}
          onCancel={() => undefined}
          onSaved={() => undefined}
          onDeleted={() => undefined}
        />
      </QueryClientProvider>
    );
    const { rerender } = render(form(person('<p>visto</p>')));
    fireEvent.change(screen.getByRole('textbox', { name: 'Profilo' }), {
      target: { value: '<p>visto ieri</p>' },
    });
    // Someone adds an image to the same field; the record refetches under the open form.
    rerender(form(person('<p><img src="/media/f-2/foto.png" alt="foto.png"> visto</p>')));
    expect(screen.getByRole('note').textContent).toContain("chiedi all'agente");
    expect(screen.queryByRole('textbox', { name: 'Profilo' })).toBeNull();
    fireEvent.change(screen.getByLabelText('Qualifica'), { target: { value: 'CFO' } });
    fireEvent.click(screen.getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent).toEqual([{ custom_fields: { job_title: 'CFO' } }]);
    });
  });

  it('holds the save while a file is on its way, and saves its link once it lands', async () => {
    const sent: unknown[] = [];
    let landed: (response: Response) => void = () => undefined;
    vi.stubGlobal(
      'fetch',
      vi.fn((input: string, init: RequestInit) => {
        if (input === '/api/crm/files') {
          return new Promise<Response>((resolve) => {
            landed = resolve;
          });
        }
        sent.push(JSON.parse(typeof init.body === 'string' ? init.body : 'null'));
        return Promise.resolve(new Response(JSON.stringify({ data: person('') })));
      }),
    );
    render(
      <QueryClientProvider client={new QueryClient()}>
        <CRMRecordForm
          entity="people"
          id="p-1"
          schema={SCHEMA}
          start={startForm('people', person('<p>visto</p>'), SCHEMA)}
          onCancel={() => undefined}
          onSaved={() => undefined}
          onDeleted={() => undefined}
        />
      </QueryClientProvider>,
    );
    fireEvent.change(screen.getByLabelText('Qualifica'), { target: { value: 'CFO' } });
    const save = screen.getByRole<HTMLButtonElement>('button', { name: 'Salva' });
    expect(save.disabled).toBe(false);
    fireEvent.change(screen.getByTestId('crm-attach-input'), {
      target: { files: [new File(['%PDF'], 'a.pdf')] },
    });
    await waitFor(() => {
      expect(save.disabled).toBe(true);
    });
    fireEvent.click(save);
    expect(sent).toEqual([]);
    landed(new Response(JSON.stringify({ name: 'a.pdf', url: '/api/crm/media/f-1' })));
    await waitFor(() => {
      expect(save.disabled).toBe(false);
    });
    fireEvent.click(save);
    await waitFor(() => {
      expect(sent).toEqual([
        {
          custom_fields: {
            job_title: 'CFO',
            profile: `<p>visto</p><p><a href="${window.location.origin}/api/crm/media/f-1">a.pdf</a></p>`,
          },
        },
      ]);
    });
  });

  it('edits tags as chips, and writes the options held by id', async () => {
    const sent: unknown[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
        sent.push(JSON.parse(typeof init?.body === 'string' ? init.body : 'null'));
        return Promise.resolve(new Response(JSON.stringify({ data: person('') })));
      }),
    );
    const schema: CRMSchema = {
      custom_fields: {
        tags: {
          name: 'Etichette',
          type: 'multi-select',
          options: [
            { id: 't-fiera', label: 'Fiera' },
            { id: 't-web', label: 'Web' },
          ],
        },
      },
    };
    const record = person('');
    const tagged: CRMRecord = {
      ...record,
      attributes: {
        ...record.attributes,
        custom_fields: { tags: [{ id: 't-fiera', label: 'Fiera' }] },
      },
    };
    render(
      <QueryClientProvider client={new QueryClient()}>
        <CRMRecordForm
          entity="people"
          id="p-1"
          schema={schema}
          start={startForm('people', tagged, schema)}
          onCancel={() => undefined}
          onSaved={() => undefined}
          onDeleted={() => undefined}
        />
      </QueryClientProvider>,
    );
    const fiera = screen.getByRole('button', { name: 'Fiera' });
    expect(fiera.getAttribute('aria-pressed')).toBe('true');
    fireEvent.click(screen.getByRole('button', { name: 'Web' }));
    fireEvent.click(fiera);
    fireEvent.click(screen.getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent).toEqual([{ custom_fields: { tags: ['t-web'] } }]);
    });
  });

  // What the CRM stores is not what the inputs show: a phone is formatted, a date-time cut to
  // its day, a rich text's closing paragraph dropped. None of that is a change.
  it('counts an opened record as unchanged until something is typed', () => {
    vi.spyOn(navigator, 'language', 'get').mockReturnValue('it-IT');
    const schema: CRMSchema = {
      custom_fields: {
        phone_number: { name: 'Telefono', type: 'phone' },
        due: { name: 'Scadenza', type: 'date-time' },
        profile: { name: 'Profilo', type: 'rich-editor' },
      },
    };
    const record = person('');
    const stored: CRMRecord = {
      ...record,
      attributes: {
        ...record.attributes,
        name: 'Marco Ferraris ',
        custom_fields: {
          phone_number: [{ id: '+393331234567', label: '+393331234567' }],
          due: '2026-12-11T00:00:00.000000Z',
          profile: '<ul><li><p>visto</p></li></ul><p></p>',
        },
      },
    };
    const onTyped = vi.fn();
    render(
      <QueryClientProvider client={new QueryClient()}>
        <CRMRecordForm
          entity="people"
          id="p-1"
          schema={schema}
          start={startForm('people', stored, schema)}
          onCancel={() => undefined}
          onSaved={() => undefined}
          onDeleted={() => undefined}
          onTyped={onTyped}
        />
      </QueryClientProvider>,
    );
    const phone = screen.getByLabelText<HTMLInputElement>('Telefono');
    fireEvent.focus(phone);
    fireEvent.blur(phone);
    expect(onTyped).not.toHaveBeenCalledWith(true);
    expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Salva' }).disabled).toBe(true);

    fireEvent.change(screen.getByLabelText('Scadenza'), { target: { value: '2026-12-12' } });
    expect(onTyped).toHaveBeenLastCalledWith(true);
  });

  it('writes a phone typed without its country code as the CRM takes it, and flags a wrong one', async () => {
    vi.spyOn(navigator, 'language', 'get').mockReturnValue('it-IT');
    const sent: unknown[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
        sent.push(JSON.parse(typeof init?.body === 'string' ? init.body : 'null'));
        return Promise.resolve(new Response(JSON.stringify({ data: person('') })));
      }),
    );
    const schema: CRMSchema = {
      custom_fields: { phone_number: { name: 'Telefono', type: 'phone' } },
    };
    render(
      <QueryClientProvider client={new QueryClient()}>
        <CRMRecordForm
          entity="people"
          id="p-1"
          schema={schema}
          start={startForm('people', person(''), schema)}
          onCancel={() => undefined}
          onSaved={() => undefined}
          onDeleted={() => undefined}
        />
      </QueryClientProvider>,
    );
    const phone = screen.getByLabelText('Telefono');
    const save = screen.getByRole('button', { name: 'Salva' });
    // An empty list offers no second entry (UI audit 2026-12-08, L2).
    expect(screen.queryByRole('button', { name: 'Aggiungi' })).toBeNull();
    fireEvent.focus(phone);
    fireEvent.change(phone, { target: { value: '339 12' } });
    // Still typing: no warning yet.
    expect(phone.getAttribute('aria-invalid')).toBe('false');
    fireEvent.blur(phone);
    expect(phone.getAttribute('aria-invalid')).toBe('true');
    expect(screen.getByText(/controlla il numero e il paese/).id).toBe(
      phone.getAttribute('aria-describedby'),
    );
    expect(save.hasAttribute('disabled')).toBe(true);
    fireEvent.focus(phone);
    fireEvent.change(phone, { target: { value: '0141 123456' } });
    fireEvent.blur(phone);
    // The +39 is the box's own fixed text now (W62): the input holds the rest.
    expect((phone as HTMLInputElement).value).toBe('0141 123456');
    expect(screen.getByRole('button', { name: 'Aggiungi' })).toBeTruthy();
    expect(phone.getAttribute('aria-invalid')).toBe('false');
    fireEvent.click(save);
    await waitFor(() => {
      expect(sent).toEqual([{ custom_fields: { phone_number: ['+390141123456'] } }]);
    });
  });

  // The fields scroll and Salva does not: an error among them stood below what is seen (W70).
  it('says why a save was refused beside Salva, out of the part that scrolls', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({ error: 'crm_refused', message: 'Telefono: al massimo 1 valore.' }),
            { status: 422 },
          ),
        ),
      ),
    );
    render(
      <QueryClientProvider client={new QueryClient()}>
        <CRMRecordForm
          entity="people"
          id="p-1"
          schema={SCHEMA}
          start={startForm('people', person(''), SCHEMA)}
          onCancel={() => undefined}
          onSaved={() => undefined}
          onDeleted={() => undefined}
        />
      </QueryClientProvider>,
    );
    fireEvent.change(screen.getByLabelText('Qualifica'), { target: { value: 'CFO' } });
    const save = screen.getByRole('button', { name: 'Salva' });
    fireEvent.click(save);
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain('al massimo 1 valore');
    expect(alert.closest('.overflow-y-auto')).toBeNull();
    expect(alert.nextElementSibling).toBe(save.closest('footer'));
  });

  const STAGE_SCHEMA: CRMSchema = {
    custom_fields: {
      stage: {
        name: 'Fase',
        type: 'select',
        options: [
          { id: 'pro', label: 'Prospezione', description: 'Ricerca di un nuovo cliente.' },
          { id: 'neg', label: 'Negoziazione', description: 'Trattativa su prezzo e condizioni.' },
        ],
      },
    },
  };

  function deal(stage: string): CRMRecord {
    return {
      id: 'd-1',
      attributes: {
        name: 'Fornitura',
        created_at: '2026-12-06T08:00:00.000000Z',
        updated_at: '2026-12-06T08:00:00.000000Z',
        custom_fields: { stage: { id: stage, label: stage } },
      },
    };
  }

  // Opening the help is not a save, and leaves what the person chose and typed as it was.
  for (const [what, id, record] of [
    ['an existing deal', 'd-1', deal('neg')],
    ['a new deal', null, undefined],
  ] as const) {
    it(`keeps the chosen stage when the help opens and closes, on ${what}`, async () => {
      const writes: string[] = [];
      vi.stubGlobal(
        'fetch',
        vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
          if (init?.method === 'POST' || init?.method === 'PATCH') writes.push(init.method);
          return Promise.resolve(new Response(JSON.stringify({ data: [] })));
        }),
      );
      render(
        <QueryClientProvider client={new QueryClient()}>
          <CRMRecordForm
            entity="opportunities"
            id={id}
            schema={STAGE_SCHEMA}
            start={startForm('opportunities', record, STAGE_SCHEMA)}
            onCancel={() => undefined}
            onSaved={() => undefined}
            onDeleted={() => undefined}
          />
        </QueryClientProvider>,
      );
      const name = screen.getByRole<HTMLInputElement>('textbox', { name: 'Nome' });
      fireEvent.change(name, { target: { value: 'Fornitura ricambi' } });
      const stage = screen.getByRole('combobox');
      const before = stage.textContent;
      fireEvent.click(screen.getByRole('button', { name: 'Spiegazione delle fasi' }));
      fireEvent.click(await screen.findByRole('button', { name: 'Chiudi' }));
      await waitFor(() => {
        expect(screen.queryByRole('dialog')).toBeNull();
      });
      expect(stage.textContent).toBe(before);
      expect(name.value).toBe('Fornitura ricambi');
      expect(writes).toEqual([]);
    });
  }
});
