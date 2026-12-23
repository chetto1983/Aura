import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

/** Documenti's own top row below `lg`. */
export function DocumentsPhoneBar({ children }: { readonly children: ReactNode }) {
  return (
    <div className="flex h-12 shrink-0 items-center gap-2 border-b border-border px-2 lg:hidden">
      {children}
    </div>
  );
}

// From the phone breakpoint up to `lg` this row's menu button is the way to the drawer: it cannot
// wait for the page, whose code may never arrive.
export function DocumentsPending({
  mobileMenu,
  children,
}: {
  readonly mobileMenu: ReactNode;
  /** The line that says what is missing, as the caller shows it. */
  readonly children: ReactNode;
}) {
  const { t } = useTranslation();
  return (
    <div className="flex h-full min-h-0 flex-col">
      <DocumentsPhoneBar>
        {mobileMenu}
        <span className="font-semibold">{t('documents.title')}</span>
      </DocumentsPhoneBar>
      {children}
    </div>
  );
}
