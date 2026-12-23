import { useRef } from 'react';
import { useLocation, useNavigate } from 'react-router';
import { useCapabilities } from '../admin/useAdmin';
import { stateKeys } from '../shell/useRoutedSurface';
import { useAuthulaProvider } from './securityApi';
import { parentOf, visiblePages, type SettingsPageId } from './settingsSections';

/** The history state of an entry that shows a page of the settings, or their list. `under` says
 * that the entry below is the page's parent, so that going back in the history leads there. */
export function settingsEntry(state: unknown, page?: SettingsPageId, under = false) {
  const { settings: _page, settingsUnder: _under, ...kept } = stateKeys(state);
  return {
    ...kept,
    surface: 'settings',
    ...(page === undefined ? {} : { settings: page }),
    ...(under ? { settingsUnder: true } : {}),
  };
}

/** Two presses of the arrow this close are one: the page is still drawn when the second lands. */
const ONE_PRESS_MS = 500;

/**
 * The page of the settings that is open, named in the history entry beside the shell's surface;
 * undefined is the list. A page this person may not see reads as the list, and the entry stays as
 * it is, because who they are and how Aura signs in may still be on their way.
 */
export function useSettingsPage() {
  const location = useLocation();
  const navigate = useNavigate();
  const entry = stateKeys(location.state);
  const inSettings = entry.surface === 'settings';
  const { isAdmin } = useCapabilities();
  const authula = useAuthulaProvider(inSettings);
  const page = inSettings
    ? visiblePages(isAdmin, authula).find(({ id }) => id === entry.settings)?.id
    : undefined;
  const address = `${location.pathname}${location.search}${location.hash}`;
  const left = useRef({ key: '', at: 0 });

  function open(next: SettingsPageId) {
    if (next === page) return;
    void navigate(address, {
      // As in useRoutedSurface: a second tap is judged against the page this one opened.
      flushSync: true,
      state: settingsEntry(location.state, next, parentOf(next) === page),
    });
  }

  function back() {
    if (page === undefined) return;
    if (entry.settingsUnder !== true) {
      void navigate(address, {
        replace: true,
        flushSync: true,
        state: settingsEntry(location.state, parentOf(page)),
      });
      return;
    }
    const now = performance.now();
    if (left.current.key === location.key && now - left.current.at < ONE_PRESS_MS) return;
    left.current = { key: location.key, at: now };
    void navigate(-1);
  }

  return { page, open, back };
}
