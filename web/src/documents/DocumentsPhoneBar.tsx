import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useLocation } from 'react-router';
import { ChevronLeft } from 'lucide-react';
import { isOpenDocument } from '@/shell/useRoutedSurface';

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
  // An open document has no other bar on a phone: a link opened cold has its way out here.
  const reading = isOpenDocument(useLocation().pathname);
  return (
    <div className="flex h-full min-h-0 flex-col">
      <DocumentsPhoneBar>
        {mobileMenu}
        {reading && (
          <Link
            to="/documents"
            aria-label={t('documents.workspace.library')}
            className="grid size-11 place-items-center rounded-lg outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <ChevronLeft aria-hidden="true" className="size-6" />
          </Link>
        )}
        <span className="font-semibold">{t('documents.title')}</span>
      </DocumentsPhoneBar>
      {children}
    </div>
  );
}
