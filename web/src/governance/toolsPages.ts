import { CalendarClock, Package, ScrollText, Server, Sparkles } from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { useCapabilities } from '../admin/useAdmin';
import type { Area, AreaPage } from '../shell/area/areaPages';

// The one registry of Strumenti's pages, in their order. Everyone has them, each leaving out
// what only an administrator may do; the activity log is the administrator's alone. The server
// refuses the rest either way.

export type ToolsPageId = 'mcp' | 'skills' | 'plugins' | 'scheduler' | 'audit';

const page = (id: ToolsPageId, icon: LucideIcon, adminOnly = false): AreaPage<ToolsPageId> => ({
  id,
  icon,
  labelKey: `governance.sections.${id}`,
  adminOnly,
});

export const TOOLS_PAGES: readonly AreaPage<ToolsPageId>[] = [
  page('mcp', Server),
  page('skills', Sparkles),
  page('plugins', Package),
  page('scheduler', CalendarClock),
  page('audit', ScrollText, true),
];

export const TOOLS_AREA: Area<ToolsPageId> = {
  surface: 'governance',
  pages: TOOLS_PAGES,
  first: 'mcp',
};

const MEMBER_PAGES = TOOLS_PAGES.filter((entry) => !entry.adminOnly);

export function useToolsPages(): readonly AreaPage<ToolsPageId>[] {
  return useCapabilities().isAdmin ? TOOLS_PAGES : MEMBER_PAGES;
}
