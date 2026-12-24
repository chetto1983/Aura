import type { LucideIcon } from 'lucide-react';
import type { SurfaceIntent } from '../modes';

// An area of the cockpit is a list and a page per topic: the settings and Strumenti. Which page is
// open is named in the history entry beside the shell's surface, as `page`, or `page/item` for a
// page of one thing of a page. This module is what both the shell and the areas read of it.

export interface AreaPage<Id extends string> {
  readonly id: Id;
  readonly icon: LucideIcon;
  readonly labelKey: string;
  /** The heading it stands under in the list. */
  readonly group?: string;
  /** A page with a parent has no row: it is opened from that page. */
  readonly parent?: Id;
  /** Hidden from a member; the server refuses its routes either way. */
  readonly adminOnly: boolean;
}

export interface Area<Id extends string> {
  readonly surface: SurfaceIntent;
  readonly pages: readonly AreaPage<Id>[];
  /** The page a desktop opens on, beside the list. */
  readonly first: Id;
}

interface EntryKeys {
  readonly surface?: unknown;
  readonly page?: unknown;
  /** The entry below this one is the page's parent, so that going back in the history leads there. */
  readonly pageUnder?: unknown;
}

export function stateKeys(state: unknown): EntryKeys {
  return typeof state === 'object' && state !== null ? state : {};
}

const AREA_SURFACES: readonly unknown[] = ['settings', 'governance'] satisfies SurfaceIntent[];

export function isAreaSurface(surface: unknown): boolean {
  return AREA_SURFACES.includes(surface);
}

/** The history state of an entry that shows a page of an area, or the area's list. */
export function areaEntry(state: unknown, surface: SurfaceIntent, page?: string, under = false) {
  const { page: _page, pageUnder: _under, ...kept } = stateKeys(state);
  return {
    ...kept,
    surface,
    ...(page === undefined ? {} : { page }),
    ...(under ? { pageUnder: true } : {}),
  };
}

export function joinPage(page: string, item?: string): string {
  return item === undefined ? page : `${page}/${item}`;
}

/** The page and, after the first slash, the item. */
export function splitPage(full: string): readonly [string, string | undefined] {
  const slash = full.indexOf('/');
  return slash === -1 ? [full, undefined] : [full.slice(0, slash), full.slice(slash + 1)];
}

/** Undefined for a page of the list. */
export function parentOf<Id extends string>(area: Area<Id>, full: string): string | undefined {
  const [page, item] = splitPage(full);
  return item === undefined ? area.pages.find(({ id }) => id === page)?.parent : page;
}

/** The id of the row that opens a page, where the focus returns. */
export const rowId = (surface: SurfaceIntent, full: string) => `${surface}-row-${full}`;
