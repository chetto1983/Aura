import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { CRMRecord, CRMSchema } from './crmApi';
import { startForm } from './crmForm';
import { CRMRecordForm } from './CRMRecordForm';
import i18n from '@/i18n/i18n';

// The list's own tests read all 245 countries (phoneEntry.test.ts); here a handful serves, and 245
// rows a time starved the files run beside this one.
vi.mock('./phoneEntry', async (importOriginal) => {
  const real = await importOriginal<typeof import('./phoneEntry')>();
  const few = ['AF', 'AD', 'CH', 'IT', 'US', 'VA'];
  return {
    ...real,
    countryList: (language: string) =>
      real.countryList(language).filter((country) => few.includes(country.code)),
  };
});

const SCHEMA: CRMSchema = { custom_fields: { phone_number: { name: 'Telefono', type: 'phone' } } };

function person(...phones: string[]): CRMRecord {
  return {
    id: 'p-1',
    attributes: {
      name: 'Marco Ferraris',
      created_at: '2026-12-06T08:00:00.000000Z',
      updated_at: '2026-12-06T08:00:00.000000Z',
      custom_fields: { phone_number: phones.map((phone) => ({ id: phone, label: phone })) },
    },
  };
}

let sent: unknown[] = [];

beforeEach(async () => {
  sent = [];
  await act(() => i18n.changeLanguage('it'));
  vi.stubGlobal(
    'fetch',
    vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
      sent.push(JSON.parse(typeof init?.body === 'string' ? init.body : 'null'));
      return Promise.resolve(new Response(JSON.stringify({ data: person() })));
    }),
  );
});

afterEach(() => {
  localStorage.clear();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function browser(language: string) {
  vi.spyOn(navigator, 'language', 'get').mockReturnValue(language);
}

function open(record: CRMRecord = person()) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <CRMRecordForm
        entity="people"
        id="p-1"
        schema={SCHEMA}
        start={startForm('people', record, SCHEMA)}
        onCancel={() => undefined}
        onSaved={() => undefined}
        onDeleted={() => undefined}
      />
    </QueryClientProvider>,
  );
}

function found<T>(item: T | null | undefined): T {
  if (item === null || item === undefined) throw new Error('not on the page');
  return item;
}

const inputs = () =>
  screen.getAllByRole<HTMLInputElement>('textbox').filter((box) => box.type === 'tel');
const input = (at = 0) => found(inputs()[at]);
const countries = () => screen.getAllByRole('button', { name: /^Paese:/ });
const country = (at = 0) => found(countries()[at]);
const save = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Salva' });
const prefix = (at = 0) =>
  input(at).closest('[data-slot="phone-box"]')?.querySelector('[data-slot="phone-prefix"]')
    ?.textContent ?? null;

function type(value: string, at = 0) {
  fireEvent.focus(input(at));
  fireEvent.change(input(at), { target: { value } });
  fireEvent.blur(input(at));
}

async function choose(name: string, at = 0) {
  fireEvent.click(country(at));
  // Searched first, as a person does.
  const search = await screen.findByPlaceholderText('Cerca un paese…');
  fireEvent.change(search, { target: { value: name } });
  fireEvent.click(await screen.findByRole('option', { name: new RegExp(`^${name} \\+`) }));
}

async function saved(...phones: string[]) {
  fireEvent.click(save());
  await waitFor(() => {
    expect(sent).toEqual([{ custom_fields: { phone_number: phones } }]);
  });
}

describe('the phone field', () => {
  it("keeps the operator's number with an Italian browser", async () => {
    browser('it-IT');
    open();
    expect(country().getAttribute('aria-label')).toBe('Paese: Italia, +39');
    expect(prefix()).toBe('+39');
    type('3248682055');
    expect(input().value).toBe('324 868 2055');
    await waitFor(() => {
      expect(country().querySelector('[data-flag="IT"] svg')).not.toBeNull();
    });
    await saved('+393248682055');
  });

  it('shows an American browser +1, and Italy once chosen, for the next field too', async () => {
    browser('en-US');
    const first = open();
    expect(prefix()).toBe('+1');
    type('3248682055');
    expect(input().value).toBe('(324) 868-2055');
    await choose('Italia');
    expect(prefix()).toBe('+39');
    await saved('+393248682055');
    first.unmount();
    open();
    expect(prefix()).toBe('+39');
  });

  it('opens a stored number in its country and sends nothing unchanged', () => {
    browser('it-IT');
    open(person('+41446681800', '+80012345678'));
    expect(input(0).value).toBe('44 668 18 00');
    expect(prefix(0)).toBe('+41');
    expect(input(1).value).toBe('+800 1234 5678');
    expect(prefix(1)).toBeNull();
    expect(country(1).getAttribute('aria-label')).toBe('Paese: nessuno');
    for (const box of inputs()) {
      fireEvent.focus(box);
      fireEvent.blur(box);
    }
    expect(save().disabled).toBe(true);
  });

  it('keeps a number with no country beside one that changes', async () => {
    browser('it-IT');
    open(person('+80012345678'));
    fireEvent.click(screen.getByRole('button', { name: 'Aggiungi' }));
    type('324 868 2055', 1);
    await saved('+80012345678', '+393248682055');
  });

  it('moves to the country of a pasted number, and never doubles the prefix', async () => {
    browser('it-IT');
    open();
    type('0041 44 668 18 00');
    expect(prefix()).toBe('+41');
    expect(input().value).toBe('44 668 18 00');
    type('+41 44 668 18 00');
    expect(input().value).toBe('44 668 18 00');
    await saved('+41446681800');
  });

  it('reads the digits again under a new country, and loses none', async () => {
    browser('it-IT');
    open();
    type('044 668 18 00');
    expect(input().getAttribute('aria-invalid')).toBe('true');
    await choose('Svizzera');
    expect(input().value).toBe('044 668 18 00');
    await choose('Italia');
    expect(input().value).toBe('044 668 18 00');
    await choose('Svizzera');
    await saved('+41446681800');
  });

  it.each(['a click', 'Enter'])(
    'puts the caret at the end of the number after a country is chosen with %s',
    async (how) => {
      browser('it-IT');
      open();
      type('44 668');
      fireEvent.click(country());
      const search = await screen.findByPlaceholderText('Cerca un paese…');
      fireEvent.change(search, { target: { value: 'Svizzera' } });
      const option = await screen.findByRole('option', { name: /^Svizzera \+/ });
      if (how === 'Enter') fireEvent.keyDown(search, { key: 'Enter' });
      else fireEvent.click(option);
      await waitFor(() => {
        expect(document.activeElement).toBe(input());
      });
      expect([input().selectionStart, input().selectionEnd]).toEqual([6, 6]);
      // Still in the box: the wrong number is flagged only once the whole of it is left.
      expect(input().getAttribute('aria-invalid')).toBe('false');
      act(() => {
        input().blur();
      });
      expect(input().getAttribute('aria-invalid')).toBe('true');
    },
  );

  it('gives the focus back to the country button when the list is closed with Escape', async () => {
    browser('it-IT');
    open();
    act(() => {
      country().focus();
    });
    fireEvent.click(country());
    const search = await screen.findByPlaceholderText('Cerca un paese…');
    fireEvent.keyDown(search, { key: 'Escape' });
    await waitFor(() => {
      expect(document.activeElement).toBe(country());
    });
  });

  // Radix leaves the focus nowhere after a click on nothing; one on another field is where the
  // person went.
  it.each(['nothing', 'another field'])(
    'after a click outside on %s, leaves the focus where it belongs',
    async (where) => {
      browser('it-IT');
      open();
      fireEvent.click(country());
      await screen.findByPlaceholderText('Cerca un paese…');
      // The list starts to watch for outside presses one tick after it opens.
      await act(() => new Promise((resolve) => setTimeout(resolve, 0)));
      const other = screen.getByLabelText<HTMLInputElement>('Nome');
      const outside = where === 'nothing' ? document.body : other;
      fireEvent.pointerDown(outside, { pointerType: 'mouse', button: 0 });
      fireEvent.pointerUp(outside, { pointerType: 'mouse', button: 0 });
      fireEvent.click(outside);
      if (where !== 'nothing') {
        act(() => {
          other.focus();
        });
      }
      await waitFor(() => {
        expect(screen.queryByPlaceholderText('Cerca un paese…')).toBeNull();
        expect(document.activeElement).toBe(where === 'nothing' ? country() : other);
      });
    },
  );

  it('keeps two numbers apart, and the second as it was when the first is removed', async () => {
    browser('it-IT');
    open(person('+393248682055'));
    fireEvent.click(screen.getByRole('button', { name: 'Aggiungi' }));
    await choose('Svizzera', 1);
    type('44 668', 1);
    expect(prefix(0)).toBe('+39');
    fireEvent.click(found(screen.getAllByRole('button', { name: 'Togli' })[0]));
    expect(inputs()).toHaveLength(1);
    expect(input().value).toBe('44 668');
    expect(prefix()).toBe('+41');
    expect(save().disabled).toBe(true);
    type('44 668 18 00');
    await saved('+41446681800');
  });

  it('takes an extension, and keeps it through an edit', async () => {
    browser('it-IT');
    open();
    type('02 7654321 int. 12');
    expect(input().value).toBe('02 765 4321 int. 12');
    await saved('+39027654321;ext=12');
  });

  it('keeps a stored extension when the number changes', async () => {
    browser('it-IT');
    open(person('+39027654321;ext=12'));
    expect(input().value).toBe('02 765 4321 int. 12');
    type('02 765 4322 int. 12');
    await saved('+39027654322;ext=12');
  });

  it('flags a wrong number with the box and a sentence, only once the typing is over', () => {
    browser('it-IT');
    open();
    const box = () => found(input().closest<HTMLElement>('[data-slot="phone-box"]'));
    fireEvent.blur(input());
    expect(input().getAttribute('aria-invalid')).toBe('false');
    fireEvent.focus(input());
    fireEvent.change(input(), { target: { value: '339 12' } });
    expect(input().getAttribute('aria-invalid')).toBe('false');
    // From the number to the country button is still the same box.
    fireEvent.blur(input(), { relatedTarget: country() });
    expect(input().getAttribute('aria-invalid')).toBe('false');
    fireEvent.blur(country());
    expect(input().getAttribute('aria-invalid')).toBe('true');
    expect(box().className).toContain('border-danger');
    expect(screen.getByText(/controlla il numero e il paese/).id).toBe(
      input().getAttribute('aria-describedby'),
    );
    expect(save().disabled).toBe(true);
  });

  it('keeps words typed beside a number, and flags them', () => {
    browser('it-IT');
    open();
    type('324 868 2055 ufficio');
    expect(input().value).toBe('324 868 2055 ufficio');
    expect(input().getAttribute('aria-invalid')).toBe('true');
    expect(save().disabled).toBe(true);
  });

  it('flags a foreign number typed under Italy without its code, never sending it as +39', () => {
    browser('it-IT');
    open();
    type('33 1 42 68 53 00');
    expect(input().getAttribute('aria-invalid')).toBe('true');
    expect(prefix()).toBe('+39');
    expect(save().disabled).toBe(true);
    type('+33 1 42 68 53 00');
    expect(prefix()).toBe('+33');
    expect(input().getAttribute('aria-invalid')).toBe('false');
  });

  it('asks for one number a box, and leaves what may be two as written', () => {
    browser('it-IT');
    open();
    type('02 7654321/8');
    expect(input().value).toBe('02 7654321/8');
    expect(screen.getByText(/un numero per casella, e un interno come int\. 12/).id).toBe(
      input().getAttribute('aria-describedby'),
    );
    expect(save().disabled).toBe(true);
    // Typed key by key: the tail is not spaced into the number.
    fireEvent.focus(input());
    for (const value of ['02 7654321 -', '02 7654321 - ', '02 7654321 - 1', '02 7654321 - 12']) {
      fireEvent.change(input(), { target: { value } });
      expect(input().value).toBe(value);
    }
    fireEvent.blur(input());
    expect(input().value).toBe('02 7654321 - 12');
  });

  // Safari gives a tapped button no focus: the box must not take that tap for leaving it.
  it('keeps the focus in the number through a tap on the rest of the box', async () => {
    browser('it-IT');
    open();
    const box = found(input().closest('[data-slot="phone-box"]'));
    const prefixed = found(box.querySelector('[data-slot="phone-prefix"]'));
    expect(fireEvent.mouseDown(country())).toBe(false);
    expect(fireEvent.mouseDown(prefixed)).toBe(false);
    expect(fireEvent.mouseDown(input())).toBe(true);
    fireEvent.click(country());
    // The list is portalled out of the box: its own taps are left alone.
    expect(fireEvent.mouseDown(await screen.findByPlaceholderText('Cerca un paese…'))).toBe(true);
  });

  it('puts the caret in the number on a tap on the prefix', () => {
    browser('it-IT');
    open();
    const box = found(input().closest('[data-slot="phone-box"]'));
    const fixed = found(box.querySelector('[data-slot="phone-prefix"]'));
    expect(fixed.getAttribute('aria-hidden')).toBe('true');
    fireEvent.click(fixed);
    expect(document.activeElement).toBe(input());
  });

  it('lists the chosen country first, and finds one by name, code or letters', async () => {
    browser('it-IT');
    open();
    fireEvent.click(country());
    const search = await screen.findByPlaceholderText('Cerca un paese…');
    const options = () => screen.getAllByRole('option').map((option) => option.textContent);
    expect(options()[0]).toContain('Italia');
    expect(options()[1]).toContain('Afghanistan');
    expect(screen.getAllByRole('option')[0]?.getAttribute('aria-current')).toBe('true');
    fireEvent.change(search, { target: { value: 'CH' } });
    expect(options()[0]).toContain('Svizzera');
    fireEvent.change(search, { target: { value: '+376' } });
    expect(options()).toHaveLength(1);
    fireEvent.change(search, { target: { value: 'zzz' } });
    expect(screen.queryByRole('option')).toBeNull();
    expect(within(screen.getByRole('dialog')).getByText('Nessun paese trovato.')).toBeTruthy();
  });
});
