import { useCallback, useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { useLocation, useNavigate } from 'react-router';
import { useCapabilities } from '../admin/useAdmin';
import { usePhoneShell } from '../shell/breakpoints';
import type { SurfaceIntent } from '../shell/modes';
import { stateKeys, type useRoutedSurface } from '../shell/useRoutedSurface';
import { useAuthulaAnswer } from './securityApi';
import { parentOf, settingsPage, visiblePages, type SettingsPageId } from './settingsSections';
import { settingsEntry, useSettingsPage } from './useSettingsPage';

// What the shell needs of the settings: the one-shot link, their name in the phone's bar, and what
// choosing Impostazioni does while a page of theirs is open.

type SetSurface = ReturnType<typeof useRoutedSurface>['setSurface'];

/** The page and the pages it is reached through, outermost first. */
function wayTo(page: SettingsPageId): SettingsPageId[] {
  const parent = parentOf(page);
  return parent === undefined ? [page] : [...wayTo(parent), page];
}

/**
 * `?settings=<id>` opens a page of the settings and leaves the address. On a phone the list, and
 * the page's parent if it has one, are put under it for Back, which in Chrome finds them only once
 * the person has tapped the page: it skips the entries a page adds without a user activation. An id
 * nobody has opens nothing, and a page this person has not opens the list. `onOpen` runs when a
 * page opens.
 */
export function useSettingsLink(onOpen: () => void) {
  const location = useLocation();
  const navigate = useNavigate();
  const phone = usePhoneShell();
  const { isAdmin, answered } = useCapabilities();
  const asked = new URLSearchParams(location.search).get('settings');
  const asksSecurity = asked === 'security';
  const authula = useAuthulaAnswer(asksSecurity);
  // By entry, not by effect run: StrictMode runs an effect twice, and a later link is a new entry.
  const followed = useRef('');
  useEffect(() => {
    if (asked === null || followed.current === location.key) return;
    // Security waits to know whether there is one: opened blindly, it would be a second list.
    if (asksSecurity && authula === undefined) {
      // Meanwhile the entry names the settings, or the shell, reopening Documents on an address
      // with no page, would take the link away.
      if (stateKeys(location.state).surface !== 'settings') {
        void navigate(`${location.pathname}${location.search}${location.hash}`, {
          replace: true,
          state: settingsEntry(location.state),
        });
      }
      return;
    }
    followed.current = location.key;

    const page = settingsPage(asked);
    if (page === undefined) {
      const params = new URLSearchParams(location.search);
      params.delete('settings');
      const search = params.size === 0 ? '' : `?${params.toString()}`;
      void navigate(`${location.pathname}${search}${location.hash}`, {
        replace: true,
        state: location.state as unknown,
      });
      return;
    }

    const seen = visiblePages(isAdmin || !answered, authula ?? false);
    const way = seen.includes(page) ? wayTo(page.id) : [];
    async function follow() {
      // One at a time: a navigation still on its way is dropped by the next.
      await navigate('/', {
        replace: true,
        state: settingsEntry(location.state, phone ? undefined : way.at(-1)),
      });
      if (!phone) return;
      for (const step of way) {
        await navigate('/', { state: settingsEntry(location.state, step, true) });
      }
    }
    onOpen();
    void follow();
  }, [answered, asked, asksSecurity, authula, isAdmin, location, navigate, onOpen, phone]);
}

/** The shell's setSurface, except that Impostazioni chosen on a page of theirs opens the list on a
 * phone, where the list is not in view. */
export function useSettingsChoice(surface: SurfaceIntent, setSurface: SetSurface): SetSurface {
  const phone = usePhoneShell();
  const location = useLocation();
  const navigate = useNavigate();
  const { page, back } = useSettingsPage();
  return useCallback(
    (next, path, options) => {
      if (next !== 'settings' || surface !== 'settings' || path !== undefined) {
        setSurface(next, path, options);
        return;
      }
      if (!phone || page === undefined) return;
      if (parentOf(page) === undefined) back();
      else {
        void navigate(`${location.pathname}${location.search}${location.hash}`, {
          replace: true,
          state: settingsEntry(location.state),
        });
      }
    },
    [back, location, navigate, page, phone, setSurface, surface],
  );
}

/** The phone's bar on every page but the chat: the page's name and, on a page of the settings, the
 * arrow to where it was opened from. */
export function useSettingsBar(surface: SurfaceIntent): {
  readonly title: string;
  readonly onBack: (() => void) | undefined;
} {
  const { t } = useTranslation();
  const { page, back } = useSettingsPage();
  const labelKey = settingsPage(page)?.labelKey ?? `shell.modes.${surface}`;
  return { title: t(labelKey), onBack: page === undefined ? undefined : back };
}
