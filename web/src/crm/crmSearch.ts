import { crmBase, fetchCRMRecord, type CRMEntity, type CRMKind } from './crmApi';
import { getJSON } from '@/api/json';

/** A record Relaticle's search found: the daemon gives its entity and id, never Relaticle's URL. */
export interface CRMSearchHit {
  readonly entity: CRMKind;
  readonly id: string;
  readonly title: string;
  /** A person's or a deal's company; absent for the other records and for none. */
  readonly subtitle?: string;
}

export interface CRMSearchAnswer {
  readonly results: readonly CRMSearchHit[];
  /** Some entity had more hits than the box shows. */
  readonly truncated: boolean;
}

/** Searches every entity at once: names, emails, phones, note bodies, task descriptions. */
export function searchCRM(text: string, signal?: AbortSignal): Promise<CRMSearchAnswer> {
  return getJSON<CRMSearchAnswer>(`${crmBase}/search?q=${encodeURIComponent(text)}`, signal);
}

/** The relations a task or a note may belong to, in the order one is opened. */
const OWNERS = ['people', 'companies', 'opportunities'] as const satisfies readonly CRMEntity[];

/** The record a task or a note belongs to, which has the panel that shows it: its first person,
 * else its first company, else its first deal, with its name; null when it belongs to none. */
export async function ownerOf(
  entity: 'tasks' | 'notes',
  id: string,
): Promise<{ readonly entity: CRMEntity; readonly id: string; readonly name: string } | null> {
  const { data } = await fetchCRMRecord(entity, id, OWNERS);
  for (const owner of OWNERS) {
    const first = data[owner]?.[0];
    if (first !== undefined) return { entity: owner, id: first.id, name: first.name };
  }
  return null;
}
