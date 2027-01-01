import { lazy, Suspense, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCapabilities } from '../admin/useAdmin';
import { AreaList } from '../shell/area/AreaList';
import type { AreaPage } from '../shell/area/areaPages';
import { AreaWorkspace } from '../shell/area/AreaWorkspace';
import { useAreaPage } from '../shell/area/useAreaPage';
import { ADD_CONNECTOR, useConnectorTitle } from './connectors/useConnectors';
import { TOOLS_AREA, useToolsPages, type ToolsPageId } from './toolsPages';

const ConnectorsPage = lazy(() =>
  import('./connectors/ConnectorsPage').then((m) => ({ default: m.ConnectorsPage })),
);
const ConnectorPage = lazy(() =>
  import('./connectors/ConnectorPage').then((m) => ({ default: m.ConnectorPage })),
);
const AddConnectorPage = lazy(() =>
  import('./McpInstallPanel').then((m) => ({ default: m.AddConnectorPage })),
);
const SkillsBoard = lazy(() => import('./SkillsBoard').then((m) => ({ default: m.SkillsBoard })));
const PluginsBoard = lazy(() =>
  import('./PluginsBoard').then((m) => ({ default: m.PluginsBoard })),
);
const SchedulerBoard = lazy(() =>
  import('./SchedulerBoard').then((m) => ({ default: m.SchedulerBoard })),
);
// The per-identity activity feed lives here, not in Settings: it is a log to read, not a
// control to set. It is the administrator's.
const AdminAuditView = lazy(() =>
  import('../audit/AdminAuditView').then((m) => ({ default: m.AdminAuditView })),
);

// Strumenti: what Aura can use and does, in the settings' shape. The connectors' pages stand in
// the area's column, as the settings' do; the other boards still draw and scroll themselves.
const whole = (page: AreaPage<ToolsPageId>) => page.id !== 'mcp';

export default function GovernanceWorkspace() {
  const { t } = useTranslation();
  const visible = useToolsPages();
  const shown = useAreaPage(TOOLS_AREA, visible);
  const itemName = useConnectorTitle(shown.page, shown.item);
  // A connector that went while its page was open is said on the list it leads back to.
  const [gone, setGone] = useState(false);
  return (
    <AreaWorkspace
      area={TOOLS_AREA}
      visible={visible}
      whole={whole}
      itemName={itemName}
      list={(current, onOpen) => (
        <AreaList
          area={TOOLS_AREA}
          visible={visible}
          current={current}
          onOpen={(page) => {
            setGone(false);
            onOpen(page);
          }}
          label={t('shell.modes.governance')}
        />
      )}
      render={(page, item, { open, back }) => (
        // Here, so that a board's code on its way leaves the list where it is.
        <Suspense
          fallback={
            <div
              role="status"
              className="grid h-full place-items-center p-8 text-sm text-text-muted"
            >
              {t('governance.loading')}
            </div>
          }
        >
          <ToolsPageBody
            page={page}
            item={item}
            gone={gone}
            onOpenServer={(name) => {
              setGone(false);
              open('mcp', name);
            }}
            onLeave={(wasGone = false) => {
              setGone(wasGone);
              back();
            }}
          />
        </Suspense>
      )}
    />
  );
}

function ToolsPageBody({
  page,
  item,
  gone,
  onOpenServer,
  onLeave,
}: {
  readonly page: ToolsPageId;
  readonly item: string | undefined;
  readonly gone: boolean;
  readonly onOpenServer: (name: string) => void;
  readonly onLeave: (gone?: boolean) => void;
}) {
  const { isAdmin } = useCapabilities();
  switch (page) {
    case 'mcp':
      // The connectors are the installation's: adding one is the administrator's.
      if (item === undefined || (item === ADD_CONNECTOR && !isAdmin))
        return <ConnectorsPage gone={gone} onOpen={onOpenServer} />;
      if (item === ADD_CONNECTOR) return <AddConnectorPage onClose={onLeave} />;
      return <ConnectorPage name={item} onLeave={onLeave} />;
    case 'skills':
      return <SkillsBoard />;
    case 'plugins':
      return <PluginsBoard onOpenServer={onOpenServer} />;
    case 'scheduler':
      return <SchedulerBoard />;
    case 'audit':
      // The boards own their own scroll; the audit feed is a plain section, so its pane
      // supplies the scroller and page gutters it would otherwise lack.
      return (
        <div className="h-full min-h-0 overflow-y-auto">
          <div className="mx-auto w-full max-w-5xl px-4 py-6 sm:px-6">
            <AdminAuditView />
          </div>
        </div>
      );
  }
}
