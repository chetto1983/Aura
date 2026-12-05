import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Kbd } from '@/components/ui/kbd';
import { shortcutsFor, useShortcuts, type ShortcutArea } from '@/lib/shortcuts';

const AREA_LABEL: Readonly<Record<ShortcutArea, string>> = {
  global: 'shortcuts.areaGlobal',
  'documents.list': 'shortcuts.areaList',
  'documents.detail': 'shortcuts.areaDetail',
};

const KEY_LABEL: Readonly<Record<string, string>> = {
  ArrowLeft: '←',
  ArrowRight: '→',
  Escape: 'Esc',
};

const onMac = () => /Mac|iPhone|iPad/.test(navigator.userAgent);

function keyLabels(keys: string): string[] {
  if (keys.startsWith('Mod+'))
    return [onMac() ? '⌘' : 'Ctrl', keys.slice('Mod+'.length).toUpperCase()];
  return [KEY_LABEL[keys] ?? (keys.length === 1 ? keys.toUpperCase() : keys)];
}

/** The help sheet on "?" (spec A6): the keys of the area the page is in, and the global ones.
 * It only reads the registry; nothing here binds an area's keys. */
export function ShortcutsSheet({ area }: { readonly area: ShortcutArea }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  useShortcuts('global', {
    help: () => {
      setOpen(true);
    },
  });
  const groups: readonly ShortcutArea[] = area === 'global' ? ['global'] : [area, 'global'];
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('shortcuts.title')}</DialogTitle>
          <DialogDescription>{t('shortcuts.hint')}</DialogDescription>
        </DialogHeader>
        {groups.map((group) => (
          <section key={group} aria-label={t(AREA_LABEL[group])}>
            <h3 className="mb-1 text-xs font-semibold uppercase tracking-wide text-text-muted">
              {t(AREA_LABEL[group])}
            </h3>
            <dl className="grid grid-cols-[1fr_auto] gap-x-4 gap-y-1.5 text-sm">
              {shortcutsFor(area)
                .filter((s) => s.area === group)
                .map((s) => (
                  <div key={`${s.area}:${s.id}`} className="contents">
                    <dt>{t(s.labelKey)}</dt>
                    <dd className="flex justify-end gap-1">
                      {keyLabels(s.keys).map((label) => (
                        <Kbd key={label}>{label}</Kbd>
                      ))}
                    </dd>
                  </div>
                ))}
            </dl>
          </section>
        ))}
      </DialogContent>
    </Dialog>
  );
}
