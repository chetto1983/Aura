import type { ReactNode } from 'react';
import { Button } from '@/components/ui/button';

/** A primary action's words: shown from `sm` up; on a phone the icon alone, the words still its
 * accessible name. */
export function ToolLabel({ children }: { readonly children: ReactNode }) {
  return <span className="max-sm:sr-only">{children}</span>;
}

/** A secondary toolbar action (fields, stages, export, import, address book): its words only from
 * `xl` up, so below it the toolbar keeps to one row beside the search; the icon alone keeps the
 * words as its name and its tooltip (UI audit 2026-12-08, H5, M10). */
export function ToolButton({
  icon,
  label,
  onClick,
}: {
  readonly icon: ReactNode;
  readonly label: string;
  readonly onClick: () => void;
}) {
  return (
    <Button type="button" size="sm" variant="outline" title={label} onClick={onClick}>
      {icon}
      <span className="max-xl:sr-only">{label}</span>
    </Button>
  );
}
