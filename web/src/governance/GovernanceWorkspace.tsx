import { lazy, Suspense } from 'react';
import { useTranslation } from 'react-i18next';
import { AreaList } from '../shell/area/AreaList';
import { AreaWorkspace } from '../shell/area/AreaWorkspace';
import { TOOLS_AREA, useToolsPages, type ToolsPageId } from './toolsPages';

const McpBoard = lazy(() => import('./McpBoard').then((m) => ({ default: m.McpBoard })));
const SkillsBoard = lazy(() => import('./SkillsBoard').then((m) => ({ default: m.SkillsBoard })));
const PluginsBoard = lazy(() =>
  import('./PluginsBoard').then((m) => ({ default: m.PluginsBoard })),
);
const SchedulerBoard = lazy(() =>
  import('./SchedulerBoard').then((m) => ({ default: m.SchedulerBoard })),
);
// The per-identity activity feed lives here, not in Settings: it is a log to read, not a
// control to set, and it shares the roster + governance.write gate with the other boards.
const AdminAuditView = lazy(() =>
  import('../audit/AdminAuditView').then((m) => ({ default: m.AdminAuditView })),
);

const whole = () => true;

// Strumenti: what Aura can use and does, in the settings' shape. Each board still draws its page.
export default function GovernanceWorkspace() {
  const { t } = useTranslation();
  const visible = useToolsPages();
  return (
    <AreaWorkspace
      area={TOOLS_AREA}
      visible={visible}
      whole={whole}
      list={(current, onOpen) => (
        <AreaList
          area={TOOLS_AREA}
          visible={visible}
          current={current}
          onOpen={onOpen}
          label={t('shell.modes.governance')}
        />
      )}
      render={(page, item, { open }) => (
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
            onOpenServer={(name) => {
              open('mcp', name);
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
  onOpenServer,
}: {
  readonly page: ToolsPageId;
  readonly item: string | undefined;
  readonly onOpenServer: (name: string) => void;
}) {
  switch (page) {
    case 'mcp':
      return <McpBoard initialServer={item} />;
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
