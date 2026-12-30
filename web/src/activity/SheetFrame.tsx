import { useEffect, useState, type ReactNode } from 'react';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { usePhoneShell } from '../shell/breakpoints';
import { Drawer } from '../shell/Drawer';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog';

// The frame of the panel's sheets: in the middle of the page, and from the bottom on a phone.

const NAME_CLASS =
  'line-clamp-2 font-display text-[1.25rem] font-semibold text-text [overflow-wrap:anywhere]';

/** Whether the name at the top, two lines at most, lost its end. */
function useCut(name: string) {
  const [heading, setHeading] = useState<HTMLHeadingElement | null>(null);
  const [cut, setCut] = useState(false);
  useEffect(() => {
    if (heading === null) return undefined;
    const sizes = new ResizeObserver(() => {
      setCut(heading.scrollHeight > heading.clientHeight + 1);
    });
    sizes.observe(heading);
    return () => {
      sizes.disconnect();
    };
  }, [heading, name]);
  return { setHeading, cut };
}

export function SheetFrame({
  name,
  caption,
  state,
  onClose,
  children,
}: {
  readonly name: string;
  /** What kind of thing the sheet is of, over its name. */
  readonly caption?: string;
  /** Where that thing stands, under its name. */
  readonly state?: ReactNode;
  readonly onClose: () => void;
  readonly children: ReactNode;
}) {
  const { t } = useTranslation();
  const phone = usePhoneShell();
  const { setHeading, cut } = useCut(name);
  // The name, the state and the way out stay while what is under them scrolls. `top` is where the
  // sheet's own padding would hold them short of its edge; the margins give it back.
  const body = (heading: ReactNode, top: string) => (
    <div className="flex min-w-0 flex-col gap-4">
      <header className={`sticky z-10 -mx-1 -mb-2 flex flex-col gap-4 bg-surface px-1 pb-2 ${top}`}>
        <div className="flex items-start gap-2">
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
        </div>
        {state}
      </header>
      {cut ? (
        <p aria-hidden="true" className="text-[0.9375rem] text-text [overflow-wrap:anywhere]">
          {name}
        </p>
      ) : null}
      {children}
    </div>
  );

  if (phone) {
    return (
      <Drawer open side="bottom" hideHeader title={name} onClose={onClose}>
        <div className="px-4 pb-4">
          {body(
            <h2 ref={setHeading} className={NAME_CLASS}>
              {name}
            </h2>,
            'top-0',
          )}
        </div>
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
        {body(
          <DialogTitle ref={setHeading} className={NAME_CLASS}>
            {name}
          </DialogTitle>,
          '-top-4 -mt-4 pt-4',
        )}
      </DialogContent>
    </Dialog>
  );
}
