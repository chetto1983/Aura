import { useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { Ellipsis } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useUpdateCenter } from '../update/updateCenterContext';
import { DrawerPages } from './DrawerPages';
import type { SurfaceIntent } from './modes';
import { NewChatButton } from './NewChatButton';
import { PhoneDrawerContext } from './phoneDrawerContext';
import { Button } from '@/components/ui/button';

// Governance and Settings are behind More.
const PAGES: readonly SurfaceIntent[] = [
  'chat',
  'posta',
  'board',
  'documents',
  'crm',
  'studio',
  'graph',
];

interface PhoneDrawerProps {
  readonly active: SurfaceIntent;
  readonly modes: readonly SurfaceIntent[];
  readonly onSelect: (mode: SurfaceIntent) => void;
  readonly onMore: () => void;
  readonly onNew: () => void;
  readonly creating: boolean;
  readonly children: ReactNode;
}

export function PhoneDrawer({
  active,
  modes,
  onSelect,
  onMore,
  onNew,
  creating,
  children,
}: PhoneDrawerProps) {
  const { t } = useTranslation();
  const updateWaiting = useUpdateCenter()?.indicatorVisible === true;
  const [searching, setSearching] = useState(false);
  const escapeRef = useRef<(() => boolean) | null>(null);

  // The drawer closes on an Escape nothing has claimed. A field inside, such as a row's rename,
  // answers first: it is lower in the tree.
  function onKeyDown(event: KeyboardEvent) {
    if (event.key !== 'Escape' || event.defaultPrevented) return;
    if (escapeRef.current?.() === true) event.preventDefault();
  }

  const more = (
    <Button
      type="button"
      variant="ghost"
      onClick={onMore}
      className="min-h-[2.875rem] shrink-0 px-2 text-[14px] font-medium text-text-muted hover:bg-surface-2 hover:text-text"
    >
      <Ellipsis aria-hidden="true" />
      {t('phone.more')}
      {updateWaiting ? (
        <>
          <span aria-hidden="true" className="size-2 rounded-full bg-info" />
          <span className="sr-only">, {t('update.indicator.pending')}</span>
        </>
      ) : null}
    </Button>
  );
  const newChat = (
    <NewChatButton
      creating={creating}
      onNew={onNew}
      className="min-h-[2.875rem] min-w-0 flex-1 justify-center"
    />
  );
  return (
    <PhoneDrawerContext.Provider value={{ more, newChat, onSearching: setSearching, escapeRef }}>
      {/* It scrolls only on a short page, under the list's pinned last row. */}
      <div
        role="presentation"
        onKeyDown={onKeyDown}
        className="flex h-full min-h-0 flex-col overflow-y-auto overscroll-contain bg-bg pt-[env(safe-area-inset-top)] text-text [&_nav_button]:min-h-[2.875rem]"
      >
        {searching ? null : (
          <div className="shrink-0 border-b border-border p-3">
            <DrawerPages
              pages={PAGES.filter((page) => modes.includes(page))}
              active={active}
              onSelect={onSelect}
            />
          </div>
        )}
        {children}
      </div>
    </PhoneDrawerContext.Provider>
  );
}
