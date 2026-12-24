import { CalendarClock, Package, ScrollText, Server, Sparkles } from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { useCapabilities } from '../admin/useAdmin';
import type { Area, AreaPage } from '../shell/area/areaPages';

// The one registry of Strumenti's pages, in their order. They are the administrator's.

export type ToolsPageId = 'mcp' | 'skills' | 'plugins' | 'scheduler' | 'audit';

const page = (id: ToolsPageId, icon: LucideIcon): AreaPage<ToolsPageId> => ({
  id,
  icon,
  labelKey: `governance.sections.${id}`,
  adminOnly: true,
});

export const TOOLS_PAGES: readonly AreaPage<ToolsPageId>[] = [
  page('mcp', Server),
  page('skills', Sparkles),
  page('plugins', Package),
  page('scheduler', CalendarClock),
  page('audit', ScrollText),
];

export const TOOLS_AREA: Area<ToolsPageId> = {
  surface: 'governance',
  pages: TOOLS_PAGES,
  first: 'mcp',
};

const NONE: readonly AreaPage<ToolsPageId>[] = [];

export function useToolsPages(): readonly AreaPage<ToolsPageId>[] {
  return useCapabilities().isAdmin ? TOOLS_PAGES : NONE;
}
