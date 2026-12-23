import { createContext, useContext, type ReactNode } from 'react';

// The drawer's last row is shared: its two buttons are the drawer's, and search and selection,
// which change the row, belong to the list inside it.
export interface PhoneDrawerSlots {
  readonly more: ReactNode;
  readonly newChat: ReactNode;
  /** The pages step aside while the list shows hits. */
  readonly onSearching: (searching: boolean) => void;
}

const NONE: PhoneDrawerSlots = { more: null, newChat: null, onSearching: () => undefined };

export const PhoneDrawerContext = createContext<PhoneDrawerSlots>(NONE);

export const usePhoneDrawer = () => useContext(PhoneDrawerContext);
