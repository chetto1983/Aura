import { act, fireEvent, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { renderDetail, stubServer } from './documentsTestServer';
import i18n from '@/i18n/i18n';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

async function openSimilar(id: string, heading: string) {
  renderDetail(id);
  await screen.findByRole('heading', { name: heading });
  fireEvent.keyDown(screen.getByRole('button', { name: 'Altro' }), { key: 'Enter' });
  fireEvent.click(await screen.findByRole('menuitem', { name: 'Documenti simili' }));
  return screen.findByRole('dialog', { name: 'Documenti simili' });
}

it('the Simili tab links the similar documents in their ranked order', async () => {
  stubServer();
  const panel = await openSimilar('d2', 'fattura_2026_044');
  const links = await within(panel).findAllByRole('link');
  expect(links.map((link) => link.textContent)).toEqual([
    'ddt_2026_118.pdf',
    'fattura_2026_031.pdf',
  ]);
  expect(links[0]?.getAttribute('href')).toContain('d3');
  expect(within(panel).queryByText(/parole in comune/)).toBeNull();
});

it('the Simili tab says when nothing is similar, and when only words ranked them', async () => {
  stubServer();
  const panel = await openSimilar('d3', 'ddt_2026_118');
  expect(await within(panel).findByText('Nessun documento simile nella libreria.')).toBeTruthy();
  expect(within(panel).getByText(/parole in comune/)).toBeTruthy();
  expect(within(panel).queryByRole('link')).toBeNull();
});
