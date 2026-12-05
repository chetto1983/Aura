import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { DocumentSearchBox } from './DocumentSearchBox';
import '@/i18n/i18n';

const box = () => screen.getByRole('searchbox');

it('hands every change on to the route', () => {
  const onSearch = vi.fn();
  render(<DocumentSearchBox value="" onSearch={onSearch} />);
  for (const text of ['k', 'kb', 'kbd']) fireEvent.change(box(), { target: { value: text } });
  expect(onSearch.mock.calls).toEqual([['k'], ['kb'], ['kbd']]);
});

it('a late value from the route does not overwrite the text being typed', () => {
  const onSearch = vi.fn();
  const { rerender } = render(<DocumentSearchBox value="" onSearch={onSearch} />);
  box().focus();
  fireEvent.change(box(), { target: { value: 'a' } });
  fireEvent.change(box(), { target: { value: 'ab' } });
  rerender(<DocumentSearchBox value="a" onSearch={onSearch} />);
  expect(box()).toHaveProperty('value', 'ab');
  rerender(<DocumentSearchBox value="ab" onSearch={onSearch} />);
  expect(box()).toHaveProperty('value', 'ab');
});

it('takes the route value when the search changed elsewhere, focused or not', () => {
  const onSearch = vi.fn();
  const { rerender } = render(<DocumentSearchBox value="old" onSearch={onSearch} />);
  rerender(<DocumentSearchBox value="" onSearch={onSearch} />);
  expect(box()).toHaveProperty('value', '');
  box().focus();
  fireEvent.change(box(), { target: { value: 'n' } });
  rerender(<DocumentSearchBox value="n" onSearch={onSearch} />);
  // The back button, with the focus still in the box.
  rerender(<DocumentSearchBox value="old" onSearch={onSearch} />);
  expect(box()).toHaveProperty('value', 'old');
});
