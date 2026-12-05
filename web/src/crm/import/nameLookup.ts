import { fetchCRMList, type CRMEntity } from '../crmApi';

/** A name as a person types it: spaces collapsed. */
export function spaced(text: string): string {
  return text.trim().replace(/\s+/g, ' ');
}

function sameName(a: string, b: string): boolean {
  return spaced(a).toLocaleLowerCase('it') === spaced(b).toLocaleLowerCase('it');
}

export interface Found {
  readonly ids: readonly string[];
  /** Relaticle has a further page: it may hold one more. */
  readonly more: boolean;
}

/** The records of an entity named `name`, letter case and spaces aside. */
export async function findNamed(
  entity: CRMEntity,
  name: string,
  signal: AbortSignal,
): Promise<Found> {
  signal.throwIfAborted();
  // $eq on a name minds letter case and $contains does not (measured 2026-12-05): the page of
  // names containing it is narrowed to the equal ones here.
  const page = await fetchCRMList(entity, {
    filter: { name: { $contains: spaced(name) } },
    include: [],
  });
  return {
    ids: page.items.filter((item) => sameName(item.attributes.name, name)).map((item) => item.id),
    more: page.has_more,
  };
}
