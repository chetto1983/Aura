// Every mode here is a real surface. 'tree' and 'displays' used to sit in this list as
// disabled "coming soon" tabs; a control that has never done anything is not a promise,
// it is clutter that costs a click to discover is dead.
export const MODES = [
  'chat',
  'posta',
  'board',
  'crm',
  'studio',
  'graph',
  'governance',
  'documents',
  'settings',
] as const;

export type SurfaceIntent = (typeof MODES)[number];

// What each surface says while its lazy chunk loads.
export const SURFACE_LOADING = {
  chat: 'chat.loading',
  posta: 'posta.loading',
  board: 'board.loading',
  crm: 'crm.loading',
  studio: 'studio.loading',
  graph: 'graph.loading',
  governance: 'governance.loading',
  documents: 'files.loading',
  settings: 'settings.loading',
} as const satisfies Record<SurfaceIntent, string>;

/** Where the header's and Altro's community link go. */
export const COMMUNITY_URL = 'https://github.com/chetto1983/Aura/discussions';

/** The pages in the phone's drawer, in its order. */
export const PHONE_DRAWER_PAGES: readonly SurfaceIntent[] = [
  'chat',
  'posta',
  'board',
  'documents',
  'crm',
  'studio',
  'graph',
];

/** The pages the phone's drawer leaves to Altro. */
export function isMoreMode(mode: SurfaceIntent): mode is 'governance' | 'settings' {
  return mode === 'governance' || mode === 'settings';
}

// ADMIN_MODES are the administrator-only surfaces (MUSR-01 / D-03), hidden from the nav of an
// identity without identity.create — a cosmetic hide layered over the authoritative server-side
// RequireCapability gate. Settings is not one since 2026-11-20 (spec A1): every identity owns its
// profile and its mail accounts, and the section rail drops the admin panes for a member.
export const ADMIN_MODES = ['governance'] as const satisfies readonly SurfaceIntent[];

export function isAdminMode(mode: SurfaceIntent): boolean {
  return ADMIN_MODES.includes(mode as (typeof ADMIN_MODES)[number]);
}

// MODULE_MODES are the surfaces of the modules an installation may lack or turn off, each under
// its module's name (internal/modules). GET /api/me names the modules that are on.
export const MODULE_MODES = ['crm'] as const satisfies readonly SurfaceIntent[];

function isModuleMode(mode: SurfaceIntent): boolean {
  return MODULE_MODES.includes(mode as (typeof MODULE_MODES)[number]);
}

// visibleModes filters out of a mode list the admin-only surfaces, for a non-admin identity, and
// for everyone the surface of a module that is off. `modules` is undefined until /api/me answers
// and under a daemon that predates it: then no module is taken away. Generic over the element type
// so it composes with both the desktop switcher and the mobile nav lists.
export function visibleModes<T extends SurfaceIntent>(
  modes: readonly T[],
  isAdmin: boolean,
  modules?: readonly string[],
): T[] {
  return modes.filter(
    (mode) =>
      (isAdmin || !isAdminMode(mode)) &&
      (modules === undefined || !isModuleMode(mode) || modules.includes(mode)),
  );
}
