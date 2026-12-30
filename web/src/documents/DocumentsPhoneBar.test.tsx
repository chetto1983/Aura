import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { expect, it } from 'vitest';
import { DocumentsPending } from './DocumentsPhoneBar';

const pending = (path: string) =>
  render(
    <MemoryRouter initialEntries={[path]}>
      <DocumentsPending mobileMenu={null}>…</DocumentsPending>
    </MemoryRouter>,
  );

it('offers the way to the list while an open document is still coming', () => {
  pending('/documents/document/d1');
  expect(screen.getByRole('link').getAttribute('href')).toBe('/documents');
});

it('offers none on the list itself', () => {
  pending('/documents/library');
  expect(screen.queryByRole('link')).toBeNull();
});
