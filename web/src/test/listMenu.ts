import { fireEvent, screen } from '@testing-library/react';

/** Picks an entry of the chat list's "…" menu, in the list of `scope` when the page has two. */
export function pickFromListMenu(
  name: 'Show archived' | 'Select conversations',
  scope: Pick<typeof screen, 'getByRole'> = screen,
) {
  fireEvent.keyDown(scope.getByRole('button', { name: 'List options' }), { key: 'Enter' });
  const role = name === 'Show archived' ? 'menuitemcheckbox' : 'menuitem';
  fireEvent.click(screen.getByRole(role, { name }));
}
