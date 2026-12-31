import { useTranslation } from 'react-i18next';
import { rememberControlNotice } from './controlNotice';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog';

/** Said once per device, before the first control: where typed text and a sign-in end up. */
export function FirstControlNotice({
  open,
  onOpenChange,
  onUnderstood,
}: {
  readonly open: boolean;
  readonly onOpenChange: (open: boolean) => void;
  readonly onUnderstood: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        showCloseButton={false}
        className="w-[calc(100vw-1.5rem)] max-w-sm rounded-2xl p-5 max-lg:top-auto max-lg:bottom-[calc(0.75rem+env(safe-area-inset-bottom))] max-lg:translate-y-0"
        // The page takes the focus, with the control.
        onCloseAutoFocus={(event) => {
          event.preventDefault();
        }}
      >
        <DialogTitle className="sr-only">{t('browserLive.control.take')}</DialogTitle>
        <DialogDescription className="text-[0.9375rem] leading-relaxed text-text">
          {t('browserLive.notice.text')}
        </DialogDescription>
        <Button
          type="button"
          className="self-end rounded-full"
          onClick={() => {
            rememberControlNotice();
            onOpenChange(false);
            onUnderstood();
          }}
        >
          {t('browserLive.notice.understood')}
        </Button>
      </DialogContent>
    </Dialog>
  );
}
