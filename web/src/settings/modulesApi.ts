import { getJSON, httpErrorFrom, jsonRequest } from '../api/json';
import type { SidecarState } from './sidecarsApi';

// GET /api/admin/modules and its two writes: which sellable modules this installation may use, and
// which are on (internal/modules). Admin-only.

/** Why a module may be on (the first three) or may not. */
export type ModuleReason =
  | 'licensed'
  | 'grace'
  | 'trial'
  | 'none'
  | 'invalid'
  | 'other_installation'
  | 'not_included'
  | 'expired';

export interface ModuleStatus {
  readonly name: string;
  readonly on: boolean;
  readonly allowed: boolean;
  readonly reason: ModuleReason;
  /** When the reason ends; absent when it does not. */
  readonly until?: string;
  readonly state: SidecarState;
}

export interface Modules {
  /** The code a licence is made out to. */
  readonly installation: string;
  /** Whom the licence in place was made for; empty without one. */
  readonly customer: string;
  readonly modules: readonly ModuleStatus[];
}

export const MODULES_QUERY_KEY = ['settings', 'modules'] as const;

export function fetchModules(): Promise<Modules> {
  return getJSON<Modules>('/api/admin/modules');
}

async function put(url: string, body: unknown): Promise<void> {
  const res = await jsonRequest('PUT', url, body);
  if (!res.ok) throw await httpErrorFrom(res);
}

export function switchModule(name: string, on: boolean): Promise<void> {
  return put(`/api/admin/modules/${encodeURIComponent(name)}`, { on });
}

export function saveLicence(licence: string): Promise<void> {
  return put('/api/admin/licence', { licence });
}

/** The last day that is whole before `until`: a trial ends at the hour it began, a licence at
 * 23:59:59 of its last day. */
export function lastDay(until: string, language: string): string {
  const day = new Date(Date.parse(until) - (24 * 60 * 60 - 1) * 1000);
  return new Intl.DateTimeFormat(language, { dateStyle: 'long' }).format(day);
}

/** Its container is on its way to where the switch is. */
export function isSettling({ on, state }: ModuleStatus): boolean {
  return state === 'starting' || state === (on ? 'stopped' : 'running');
}

const SETTLE_POLL_MS = 5000;

export function modulesRefetchInterval(modules: Modules | undefined): number | false {
  return modules?.modules.some(isSettling) === true ? SETTLE_POLL_MS : false;
}
