import { createContext } from 'react';

/** A record a list holds picked, by id, with the name a bulk action reports it by. */
export interface Picked {
  readonly id: string;
  readonly name: string;
}

/** What the grid's boxes read: the records picked, the page's records, and how to pick. */
export interface PickState {
  readonly picked: ReadonlyMap<string, string>;
  readonly page: readonly Picked[];
  readonly onPick: (records: readonly Picked[], on: boolean) => void;
}

export const PickContext = createContext<PickState | null>(null);
