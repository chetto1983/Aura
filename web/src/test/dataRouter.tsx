import type { ReactNode } from 'react';
import { createMemoryRouter, RouterProvider } from 'react-router';

/** The data router that a page which asks before it is left needs (useBlocker), around one element. */
export function InDataRouter({ children }: { readonly children: ReactNode }) {
  const router = createMemoryRouter([{ path: '*', element: children }]);
  return <RouterProvider router={router} />;
}
