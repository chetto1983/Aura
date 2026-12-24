import { createContext, useContext, type ReactNode, type RefObject } from 'react';

// The drawer's last row is shared: its two buttons are the drawer's, and search and selection,
// which change the row, belong to the list inside it.
export interface PhoneDrawerSlots {
  readonly more: ReactNode;
  readonly newChat: ReactNode;
  /** The pages step aside while the list shows hits. */
  readonly onSearching: (searching: boolean) => void;
  /** The list's answer to an Escape from anywhere in the drawer: true when it closed a layer. */
  readonly escapeRef: RefObject<(() => boolean) | null>;
}

const NONE: PhoneDrawerSlots = {
  more: null,
  newChat: null,
  onSearching: () => undefined,
  escapeRef: { current: null },
};

export const PhoneDrawerContext = createContext<PhoneDrawerSlots>(NONE);

export const usePhoneDrawer = () => useContext(PhoneDrawerContext);
