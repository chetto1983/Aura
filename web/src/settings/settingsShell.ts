import { useEffect, useRef } from 'react';
import { useLocation, useNavigate } from 'react-router';
import { useCapabilities } from '../admin/useAdmin';
import { areaEntry, stateKeys } from '../shell/area/areaPages';
import { usePhoneShell } from '../shell/breakpoints';
import { useAuthulaAnswer } from './securityApi';
import { settingsPage, visiblePages, type SettingsPageId } from './settingsSections';

// The one-shot link into the settings, followed by the shell.

/** The page and the pages it is reached through, outermost first. */
function wayTo(page: SettingsPageId): SettingsPageId[] {
  const parent = settingsPage(page)?.parent;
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
          state: areaEntry(location.state, 'settings'),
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
    // By id: a member's Spending is a page of another group than the one in the table.
    const way = seen.some(({ id }) => id === page.id) ? wayTo(page.id) : [];
    async function follow() {
      // One at a time: a navigation still on its way is dropped by the next.
      await navigate('/', {
        replace: true,
        state: areaEntry(location.state, 'settings', phone ? undefined : way.at(-1)),
      });
      if (!phone) return;
      for (const step of way) {
        await navigate('/', { state: areaEntry(location.state, 'settings', step, true) });
      }
    }
    onOpen();
    void follow();
  }, [answered, asked, asksSecurity, authula, isAdmin, location, navigate, onOpen, phone]);
}
