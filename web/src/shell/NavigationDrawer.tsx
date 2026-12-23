import { PhoneConversations } from '../conversations/PhoneConversations';
import type { ConversationSidebarProps } from '../conversations/ConversationSidebar';
import { ChatNavigation } from './ChatNavigation';
import { Drawer } from './Drawer';
import { MobileAppSidebar } from './MobileAppSidebar';
import type { SurfaceIntent } from './modes';
import { PhoneDrawer } from './PhoneDrawer';

interface NavigationDrawerProps {
  readonly open: boolean;
  readonly onClose: () => void;
  readonly phone: boolean;
  readonly surface: SurfaceIntent;
  readonly modes: readonly SurfaceIntent[];
  readonly onSelect: (mode: SurfaceIntent) => void;
  readonly onMore: () => void;
  readonly creating: boolean;
  readonly onNew: () => void;
  readonly list: ConversationSidebarProps;
}

/** The drawer on the left: the phone's own, or from 48rem to `lg` the pages over the rail's list. */
export function NavigationDrawer({
  open,
  onClose,
  phone,
  surface,
  modes,
  onSelect,
  onMore,
  creating,
  onNew,
  list,
}: NavigationDrawerProps) {
  return (
    <Drawer open={open} side="left" title="Aura" hideHeader={phone} onClose={onClose}>
      {phone ? (
        <PhoneDrawer
          active={surface}
          modes={modes}
          onSelect={onSelect}
          onMore={onMore}
          onNew={onNew}
          creating={creating}
        >
          <PhoneConversations {...list} />
        </PhoneDrawer>
      ) : (
        <MobileAppSidebar activeMode={surface} onModeSelect={onSelect} modes={modes}>
          <div className="flex h-full min-h-0 flex-col gap-2">
            <ChatNavigation creating={creating} onNew={onNew} {...list} />
          </div>
        </MobileAppSidebar>
      )}
    </Drawer>
  );
}
