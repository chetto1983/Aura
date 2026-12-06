import type { ReactNode } from 'react';

/** A toolbar button's words: shown from `sm` up; on a phone the icon alone, the words still its
 * accessible name. */
export function ToolLabel({ children }: { readonly children: ReactNode }) {
  return <span className="max-sm:sr-only">{children}</span>;
}
