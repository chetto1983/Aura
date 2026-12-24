import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { describe, expect, it } from 'vitest';
import '../../../i18n/i18n';
import { useUnsavedGuard } from '../useUnsavedGuard';

// What counts as leaving a form: another item of its page, another page, the other area. A stub
// form, mounted over whatever the entry says.

function Form() {
  const guard = useUnsavedGuard(true, { isPending: false, isError: false, unsent: false });
  return <>{guard}</>;
}

const HERE = { surface: 'governance', page: 'mcp/mail' };

async function move(to: object, address = '/') {
  const router = createMemoryRouter([{ path: '*', element: <Form /> }], {
    initialEntries: [{ pathname: '/', state: HERE }],
  });
  render(<RouterProvider router={router} />);
  await act(() => router.navigate(address, { state: to }));
  return router;
}

const question = () => screen.queryByRole('dialog', { name: 'You have unsaved changes' });

describe('the question of a form inside an area', () => {
  it.each([
    ['another item of the page', { surface: 'governance', page: 'mcp/crm' }],
    ['the page the item is of', { surface: 'governance', page: 'mcp' }],
    ['the list', { surface: 'governance' }],
    ['another page', { surface: 'governance', page: 'skills' }],
    ['the other area', { surface: 'settings', page: 'mcp/mail' }],
  ])('asks on the way to %s, and stays', async (_way, to) => {
    const router = await move(to);
    expect(question()).not.toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Stay' }));
    await waitFor(() => {
      expect(question()).toBeNull();
    });
    expect(router.state.location.state).toEqual(HERE);
  });

  it('does not ask when the address alone changes', async () => {
    const router = await move(HERE, '/c/abc');
    expect(question()).toBeNull();
    expect(router.state.location.pathname).toBe('/c/abc');
  });
});
