import { render } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { expect, it } from 'vitest';
import { DocumentMatch } from './DocumentMatch';

function renderAt(path: string, text: string) {
  const router = createMemoryRouter(
    [
      {
        path: '/documents/library',
        element: <DocumentMatch match={{ text, locator: 'ordinal=2' }} />,
      },
    ],
    { initialEntries: [path] },
  );
  return render(<RouterProvider router={router} />);
}

it('a content hit shows its passage with the query words marked, as elements', () => {
  const view = renderAt(
    '/documents/library?search_mode=content&q=penale%20giornaliera',
    'Art. 4: una penale giornaliera <b>dello</b> 0.3%',
  );
  const marks = Array.from(view.container.querySelectorAll('mark'), (mark) => mark.textContent);
  expect(marks).toEqual(['penale', 'giornaliera']);
  expect(view.container.querySelector('b')).toBeNull();
  expect(view.container.textContent).toContain('<b>dello</b>');
});

it('no query, no snippet', () => {
  const view = renderAt('/documents/library', 'Art. 4: una penale giornaliera');
  expect(view.container.querySelector('p')).toBeNull();
});
