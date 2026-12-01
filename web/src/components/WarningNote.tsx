import type { ReactNode } from 'react';
import { TriangleAlert } from 'lucide-react';

/** A warning the operator reads before acting: icon and text, never colour alone. */
export function WarningNote({ children }: { readonly children: ReactNode }) {
  return (
    <div
      role="note"
      className="flex items-start gap-2 rounded-lg border border-warning/40 bg-warning/10 px-3 py-2 text-sm text-warning"
    >
      <TriangleAlert aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
      <span className="wrap-anywhere">{children}</span>
    </div>
  );
}
