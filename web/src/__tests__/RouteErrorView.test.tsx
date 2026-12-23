import { StrictMode, type ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import i18n from '../i18n/i18n';
import { RouteErrorView } from '../RouteErrorView';

const STALE = 'Failed to fetch dynamically imported module: http://aura.test/assets/a.js';
const reload = vi.fn();

function Throws({ error }: { readonly error: unknown }): ReactNode {
  throw error;
}

// The shape main.tsx gives the router: a pathless parent that holds the error page.
function renderThrowing(error: unknown) {
  const router = createMemoryRouter([
    {
      errorElement: <RouteErrorView />,
      children: [{ path: '/', element: <Throws error={error} /> }],
    },
  ]);
  return render(
    <StrictMode>
      <RouterProvider router={router} />
    </StrictMode>,
  );
}

describe('RouteErrorView', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en');
    reload.mockReset();
    vi.stubGlobal('location', { reload });
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    vi.spyOn(console, 'warn').mockImplementation(() => undefined);
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('reloads by itself once for a stale chunk', () => {
    renderThrowing(new TypeError(STALE));
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it('says Aura was updated, with a button, when the chunk is still missing after the reload', () => {
    renderThrowing(new TypeError(STALE)).unmount();
    reload.mockReset();

    renderThrowing(new TypeError(STALE));
    expect(reload).not.toHaveBeenCalled();
    expect(screen.getByRole('alert').textContent).toContain(
      'Aura was updated. Reload to continue.',
    );
    fireEvent.click(screen.getByRole('button', { name: 'Reload' }));
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it('speaks Italian', async () => {
    await i18n.changeLanguage('it');
    renderThrowing(new TypeError(STALE));
    expect(screen.getByRole('alert').textContent).toContain(
      'Aura è stata aggiornata. Ricarica per continuare.',
    );
    expect(screen.getByRole('button', { name: 'Ricarica' })).toBeTruthy();
  });

  it('calls a chunk lost offline an error, not an update', () => {
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false);
    renderThrowing(new TypeError(STALE));
    expect(reload).not.toHaveBeenCalled();
    const alert = screen.getByRole('alert');
    expect(alert.textContent).toContain('Aura could not render this view.');
    expect(alert.textContent).toContain('Reload to try again.');
    fireEvent.click(screen.getByRole('button', { name: 'Reload' }));
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it.each([new Error('secret internals'), 'secret internals', { detail: 'secret internals' }])(
    'keeps %o off the page and reloads only on request',
    (error) => {
      renderThrowing(error);
      expect(reload).not.toHaveBeenCalled();
      expect(screen.getByRole('alert').textContent).toContain('Aura could not render this view.');
      expect(document.body.textContent).not.toContain('secret internals');
      fireEvent.click(screen.getByRole('button', { name: 'Reload' }));
      expect(reload).toHaveBeenCalledTimes(1);
    },
  );
});
