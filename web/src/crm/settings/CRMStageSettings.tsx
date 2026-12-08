import { useState } from 'react';
import { Settings2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ToolLabel } from '../ToolLabel';
import { CRMOptionsEditor } from './CRMOptionsEditor';
import { stagesSource } from './settingsApi';
import { useCapabilities } from '@/admin/useAdmin';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';

/** "Impostazioni CRM", the pipeline's stages, edited as the deals' `stage` field's options.
 * Nobody but an administrator sees the button: Relaticle would refuse anyone else anyway. */
export function CRMStageSettings() {
  const { t } = useTranslation();
  const { isAdmin } = useCapabilities();
  const [open, setOpen] = useState(false);
  if (!isAdmin) return null;
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true);
        }}
      >
        <Settings2 aria-hidden="true" />
        <ToolLabel>{t('crm.stages.open')}</ToolLabel>
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{t('crm.stages.title')}</DialogTitle>
            <DialogDescription>{t('crm.stages.description')}</DialogDescription>
          </DialogHeader>
          {open && (
            <CRMOptionsEditor
              source={stagesSource}
              words="crm.stages"
              onDone={() => {
                setOpen(false);
              }}
            />
          )}
        </DialogContent>
      </Dialog>
    </>
  );
}
