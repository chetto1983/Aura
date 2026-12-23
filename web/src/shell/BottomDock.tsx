import type { ReactNode } from 'react';

// The page's bottom edge. It keeps every page above the phone's own buttons and keyboard, with or
// without a cost line in it.
export function BottomDock({ children }: { readonly children: ReactNode }) {
  return (
    <div className="shell-bottom-dock grid min-h-0 border-t border-border bg-surface max-md:empty:border-t-0 pb-[max(env(safe-area-inset-bottom),0px)] [padding-bottom:calc(max(env(safe-area-inset-bottom),0px)+env(keyboard-inset-height,0px))]">
      {children}
    </div>
  );
}
