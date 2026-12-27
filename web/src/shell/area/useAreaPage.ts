import { useRef } from 'react';
import { useLocation, useNavigate } from 'react-router';
import { usePhoneShell } from '../breakpoints';
import {
  areaEntry,
  joinPage,
  parentOf,
  splitPage,
  stateKeys,
  type Area,
  type AreaPage,
} from './areaPages';

/** Two presses of the arrow this close are one: the page is still drawn when the second lands. */
const ONE_PRESS_MS = 500;

/**
 * The page of an area that is open; undefined is the list. `visible` holds the pages this person
 * may see: any other reads as the list, and the entry stays as it is, because who they are and how
 * Aura signs in may still be on their way.
 */
export function useAreaPage<Id extends string>(area: Area<Id>, visible: readonly AreaPage<Id>[]) {
  const phone = usePhoneShell();
  const location = useLocation();
  const navigate = useNavigate();
  const entry = stateKeys(location.state);
  const stated =
    entry.surface === area.surface && typeof entry.page === 'string' ? entry.page : undefined;
  const [head, rest] = stated === undefined ? [] : splitPage(stated);
  const page = visible.find(({ id }) => id === head)?.id;
  const item = page === undefined ? undefined : rest;
  const full = page === undefined ? undefined : joinPage(page, item);
  const address = `${location.pathname}${location.search}${location.hash}`;
  const left = useRef({ key: '', at: 0 });

  function open(next: Id, nextItem?: string) {
    const to = joinPage(next, nextItem);
    if (to === full) return;
    const parent = parentOf(area, to);
    // A desktop draws the area's first page on an entry that names none.
    const under = parent === full || (!phone && full === undefined && parent === area.first);
    void navigate(address, {
      // As in useRoutedSurface: a second tap is judged against the page this one opened.
      flushSync: true,
      state: areaEntry(location.state, area.surface, to, under),
    });
  }

  function back() {
    if (full === undefined) return;
    if (entry.pageUnder !== true) {
      void navigate(address, {
        replace: true,
        flushSync: true,
        state: areaEntry(location.state, area.surface, parentOf(area, full)),
      });
      return;
    }
    const now = performance.now();
    if (left.current.key === location.key && now - left.current.at < ONE_PRESS_MS) return;
    left.current = { key: location.key, at: now };
    void navigate(-1);
  }

  return { page, item, open, back };
}
