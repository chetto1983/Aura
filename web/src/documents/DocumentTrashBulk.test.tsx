import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { renderDocuments, stubServer, urlOf } from './documentsTestServer';
import i18n from '@/i18n/i18n';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

const entry = (id: string, name: string) => ({
  record_id: id,
  file_name: name,
  original_key: `clienti/${name}`,
  trashed_at: '2026-12-02T09:00:00Z',
  purge_after: '2027-01-01T09:00:00Z',
});

/** Opens the trash on three documents: preventivo, listino (its name is taken) and contratto. */
async function openTrash() {
  const server = stubServer();
  server.trash.push(entry('r-terzo', 'contratto.pdf'));
  const view = renderDocuments('/documents/trash');
  const list = await screen.findByRole('list', { name: 'Cestino' });
  await within(list).findByText('contratto.pdf');
  return { server, list, ...view };
}

/** Holds or refuses the writes a test names; every other request goes to the stub. */
function onWrite(answer: (path: string) => Promise<Response> | undefined) {
  const original = fetch;
  const sent: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const path = urlOf(input);
      if ((init?.method ?? 'GET') === 'GET') return original(input, init);
      sent.push(path);
      return answer(path) ?? original(input, init);
    }),
  );
  return sent;
}

const box = (name: string) => screen.getByRole<HTMLButtonElement>('checkbox', { name });
const button = (name: string) => screen.getByRole<HTMLButtonElement>('button', { name });
const checked = (name: string) => box(name).getAttribute('aria-checked');
const deleted = (writes: readonly { method: string; path: string }[]) =>
  writes.filter((w) => w.method === 'DELETE').map((w) => w.path.split('/').at(-1));

it('deletes the two selected documents, only after the confirmation', async () => {
  const { server, list } = await openTrash();
  fireEvent.click(box('Seleziona preventivo.pdf'));
  fireEvent.click(box('Seleziona contratto.pdf'));
  expect(screen.getByText('2 selezionati')).toBeTruthy();
  fireEvent.click(button('Elimina per sempre'));
  const dialog = await screen.findByRole('dialog', { name: 'Eliminare 2 documenti per sempre?' });
  expect(within(dialog).getByText(/Non si può annullare/)).toBeTruthy();
  expect(deleted(server.writes)).toEqual([]);
  fireEvent.click(within(dialog).getByRole('button', { name: 'Elimina per sempre' }));
  expect(await screen.findByText('2 documenti eliminati per sempre.')).toBeTruthy();
  expect(deleted(server.writes)).toEqual(['r-libero', 'r-terzo']);
  expect(within(list).queryByText('preventivo.pdf')).toBeNull();
  expect(within(list).getByText('listino.pdf')).toBeTruthy();
  expect(screen.getByText('Seleziona tutti')).toBeTruthy();
});

it('reads the names again: one may have gone with its last document', async () => {
  const { client } = await openTrash();
  const names = ['documents-labels', 'counterparty', 'documents-test'];
  client.setQueryData(names, []);
  fireEvent.click(button('Svuota cestino'));
  const dialog = await screen.findByRole('dialog', { name: 'Eliminare 3 documenti per sempre?' });
  fireEvent.click(within(dialog).getByRole('button', { name: 'Elimina per sempre' }));
  await screen.findByText('3 documenti eliminati per sempre.');
  await waitFor(() => {
    expect(client.getQueryState(names)?.isInvalidated).toBe(true);
  });
});

it('deletes nothing when the confirmation is declined', async () => {
  const { server } = await openTrash();
  fireEvent.click(box('Seleziona preventivo.pdf'));
  fireEvent.click(button('Elimina per sempre'));
  const dialog = await screen.findByRole('dialog', { name: 'Eliminare 1 documento per sempre?' });
  fireEvent.click(within(dialog).getByRole('button', { name: 'Mantieni' }));
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).toBeNull();
  });
  expect(server.writes).toEqual([]);
  expect(checked('Seleziona preventivo.pdf')).toBe('true');
});

it('empties the trash of what the dialog counted, not of what arrived after', async () => {
  const { server, list, client } = await openTrash();
  fireEvent.click(button('Svuota cestino'));
  const dialog = await screen.findByRole('dialog', { name: 'Eliminare 3 documenti per sempre?' });
  server.trash.unshift(entry('r-tardi', 'verbale.pdf'));
  await act(() => client.invalidateQueries({ queryKey: ['documents-trash'] }));
  expect(await within(list).findByText('verbale.pdf')).toBeTruthy();
  fireEvent.click(within(dialog).getByRole('button', { name: 'Elimina per sempre' }));
  expect(await screen.findByText('3 documenti eliminati per sempre.')).toBeTruthy();
  expect(deleted(server.writes)).toEqual(['r-libero', 'r-occupato', 'r-terzo']);
  expect(within(list).getByText('verbale.pdf')).toBeTruthy();
});

it('one failure does not stop the others, and stays selected', async () => {
  const { list } = await openTrash();
  onWrite((path) =>
    path.endsWith('/r-occupato') ? Promise.resolve(new Response('{}', { status: 500 })) : undefined,
  );
  fireEvent.click(box('Seleziona tutti'));
  fireEvent.click(button('Elimina per sempre'));
  const dialog = await screen.findByRole('dialog');
  fireEvent.click(within(dialog).getByRole('button', { name: 'Elimina per sempre' }));
  const line = await screen.findByRole('alert');
  expect(line.textContent).toBe('2 documenti eliminati per sempre. 1 non riuscito.');
  expect(within(list).queryByText('contratto.pdf')).toBeNull();
  expect(checked('Seleziona listino.pdf')).toBe('true');
  expect(screen.getByText('1 selezionato')).toBeTruthy();
});

it('restores a selection without asking, and names the file a refused restore found taken', async () => {
  const { server, list } = await openTrash();
  fireEvent.click(box('Seleziona preventivo.pdf'));
  fireEvent.click(box('Seleziona listino.pdf'));
  fireEvent.click(button('Ripristina'));
  expect(screen.queryByRole('dialog')).toBeNull();
  const line = await screen.findByRole('alert');
  expect(line.textContent).toBe(
    '1 documento ripristinato. 1 non riuscito. Ora c’è un altro file che si chiama «listino.pdf»: rinominalo in File, poi ripristina questo.',
  );
  expect(server.writes.map((w) => w.path)).toEqual([
    '/api/documents/trash/r-libero/restore',
    '/api/documents/trash/r-occupato/restore',
  ]);
  expect(within(list).queryByText('preventivo.pdf')).toBeNull();
  expect(checked('Seleziona listino.pdf')).toBe('true');
});

it('selects all, shows a partial selection as indeterminate, and clears it again', async () => {
  await openTrash();
  expect(checked('Seleziona tutti')).toBe('false');
  fireEvent.click(box('Seleziona listino.pdf'));
  expect(checked('Seleziona tutti')).toBe('mixed');
  fireEvent.click(box('Seleziona tutti'));
  expect(checked('Seleziona tutti')).toBe('true');
  expect(screen.getByText('3 selezionati')).toBeTruthy();
  fireEvent.click(box('Seleziona tutti'));
  expect(checked('Seleziona listino.pdf')).toBe('false');
  expect(screen.queryByRole('button', { name: 'Ripristina' })).toBeNull();
});

it('drops from the selection a document that leaves the list', async () => {
  const { server, list, client } = await openTrash();
  fireEvent.click(box('Seleziona preventivo.pdf'));
  fireEvent.click(box('Seleziona listino.pdf'));
  server.trash.splice(0, 1);
  await act(() => client.invalidateQueries({ queryKey: ['documents-trash'] }));
  await waitFor(() => {
    expect(within(list).queryByText('preventivo.pdf')).toBeNull();
  });
  expect(screen.getByText('1 selezionato')).toBeTruthy();
});

it('disables every control while it works, one request at a time', async () => {
  const { list } = await openTrash();
  let release: () => void = () => undefined;
  const held = new Promise<Response>((resolve) => {
    release = () => {
      resolve(new Response('{}', { status: 500 }));
    };
  });
  const sent = onWrite((path) => (path.includes('r-libero') ? held : undefined));
  fireEvent.click(box('Seleziona tutti'));
  fireEvent.click(button('Ripristina'));
  const working = await screen.findByText('Sto lavorando sul cestino…');
  expect(working.getAttribute('role')).toBe('status');
  const controls = [
    ...screen.getAllByRole<HTMLButtonElement>('checkbox'),
    ...within(list).getAllByRole<HTMLButtonElement>('button'),
    button('Ripristina'),
    button('Elimina per sempre'),
    button('Svuota cestino'),
  ];
  expect(controls.every((control) => control.disabled)).toBe(true);
  expect(box('Seleziona tutti').closest('[aria-busy="true"]')).toBeTruthy();
  expect(sent).toHaveLength(1);
  release();
  await waitFor(() => {
    expect(sent).toHaveLength(3);
  });
});
