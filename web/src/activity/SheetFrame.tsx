import type { ReactNode } from 'react';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { usePhoneShell } from '../shell/breakpoints';
import { Drawer } from '../shell/Drawer';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog';

// The frame of the panel's sheets: in the middle of the page, and from the bottom on a phone.

const NAME_CLASS = 'font-display text-[1.25rem] font-semibold text-text [overflow-wrap:anywhere]';

export function SheetFrame({
  name,
  caption,
  onClose,
  children,
}: {
  readonly name: string;
  /** What kind of thing the sheet is of, over its name. */
  readonly caption?: string;
  readonly onClose: () => void;
  readonly children: ReactNode;
}) {
  const { t } = useTranslation();
  const phone = usePhoneShell();
  const body = (heading: ReactNode) => (
    <div className="flex min-w-0 flex-col gap-4">
      <header className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          {caption === undefined ? null : (
            <p className="text-[0.8125rem] text-text-muted">{caption}</p>
          )}
          {heading}
        </div>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          onClick={onClose}
          aria-label={t('governance.closeAria')}
          className="size-[44px] shrink-0 text-text-muted hover:text-text"
        >
          <X data-icon aria-hidden="true" />
        </Button>
      </header>
      {children}
    </div>
  );

  if (phone) {
    return (
      <Drawer open side="bottom" hideHeader title={name} onClose={onClose}>
        <div className="px-4 pb-4">{body(<h2 className={NAME_CLASS}>{name}</h2>)}</div>
      </Drawer>
    );
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent
        showCloseButton={false}
        aria-modal="true"
        aria-describedby={undefined}
        className="max-h-[calc(100dvh-2rem)] w-[calc(100vw-2rem)] max-w-md overflow-y-auto"
      >
        {body(<DialogTitle className={NAME_CLASS}>{name}</DialogTitle>)}
      </DialogContent>
    </Dialog>
  );
}
