import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { usePolicyTools, type PolicyTool } from '../approvals/useApprovalPolicies';
import { toolNamesEn } from '../i18n/resources.toolnames';

// A tool in words: a built-in's name is the cockpit's own, an MCP tool shows the title its server
// declares, and any other keeps its code name. No server is named here.

/** Titles change only when a server is mounted or removed. */
const TITLES_STALE_MS = 5 * 60_000;

export function toolLabel(toolName: string, t: TFunction, tools: readonly PolicyTool[]): string {
  if (Object.hasOwn(toolNamesEn, toolName)) return t(`chat.toolName.${toolName}`);
  const title = tools.find((tool) => tool.name === toolName)?.title;
  return title !== undefined && title !== '' ? title : toolName;
}

export function useToolLabel(): (toolName: string) => string {
  const { t } = useTranslation();
  const { data } = usePolicyTools({ staleTime: TITLES_STALE_MS });
  return (toolName) => toolLabel(toolName, t, data ?? []);
}
