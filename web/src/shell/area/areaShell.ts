import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import { useLocation, useNavigate } from 'react-router';
import { useConnectorTitle } from '../../governance/connectors/useConnectors';
import { TOOLS_AREA, useToolsPages } from '../../governance/toolsPages';
import { SETTINGS_AREA } from '../../settings/settingsSections';
import { useSettingsPages } from '../../settings/useSettingsPage';
import { usePhoneShell } from '../breakpoints';
import type { SurfaceIntent } from '../modes';
import type { useRoutedSurface } from '../useRoutedSurface';
import { areaEntry, joinPage, parentOf, type Area, type AreaPage } from './areaPages';
import { useAreaPage } from './useAreaPage';

// What the shell needs of the areas: their page's name in the phone's bar, what choosing an area
// does while a page of it is open, and the link into one from elsewhere.

type SetSurface = ReturnType<typeof useRoutedSurface>['setSurface'];

/** The area on screen, as this person may see it. Off both areas nobody has a page. */
function useShownArea(surface: SurfaceIntent) {
  const settings = useSettingsPages(surface === 'settings');
  const tools = useToolsPages();
  const area: Area<string> = surface === 'governance' ? TOOLS_AREA : SETTINGS_AREA;
  const visible: readonly AreaPage<string>[] =
    surface === 'governance' ? tools : surface === 'settings' ? settings : [];
  return { area, visible };
}

/** The shell's setSurface, except that an area chosen on a page of its own opens its list on a
 * phone, where the list is not in view. */
export function useAreaChoice(surface: SurfaceIntent, setSurface: SetSurface): SetSurface {
  const phone = usePhoneShell();
  const location = useLocation();
  const navigate = useNavigate();
  const { area, visible } = useShownArea(surface);
  const { page, item, back } = useAreaPage(area, visible);
  return useCallback(
    (next, path, options) => {
      if (next !== surface || surface !== area.surface || path !== undefined) {
        setSurface(next, path, options);
        return;
      }
      if (!phone || page === undefined) return;
      if (parentOf(area, joinPage(page, item)) === undefined) back();
      else {
        void navigate(`${location.pathname}${location.search}${location.hash}`, {
          replace: true,
          state: areaEntry(location.state, area.surface),
        });
      }
    },
    [area, back, item, location, navigate, page, phone, setSurface, surface],
  );
}

/** A link from another surface to a page of an area, in one entry. */
export function useOpenAreaPage(setSurface: SetSurface) {
  return useCallback(
    (surface: SurfaceIntent, page: string, item?: string) => {
      setSurface(surface, undefined, { page: joinPage(page, item) });
    },
    [setSurface],
  );
}

/** The phone's bar on every page but the chat: the page's name and, on a page of an area, the
 * arrow to where it was opened from. A page of one thing is named after it. */
export function useAreaBar(surface: SurfaceIntent): {
  readonly title: string;
  readonly onBack: (() => void) | undefined;
} {
  const { t } = useTranslation();
  const { area, visible } = useShownArea(surface);
  const { page, item, back } = useAreaPage(area, visible);
  const connector = useConnectorTitle(page, item);
  const labelKey = visible.find(({ id }) => id === page)?.labelKey ?? `shell.modes.${surface}`;
  return {
    title: item === undefined ? t(labelKey) : (connector ?? item),
    onBack: page === undefined ? undefined : back,
  };
}
