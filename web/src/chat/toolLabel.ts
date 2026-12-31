import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { usePolicyTools, type PolicyTool } from '../approvals/useApprovalPolicies';
import { toolNamesEn } from '../i18n/resources.toolnames';
import { browserWords } from './browser/liveBrowserSession';

// A tool in words: a built-in's name is the cockpit's own, an MCP tool shows the title its server
// declares, and any other keeps its code name. A browser call says what it does to the page. No
// server is named here.

/** Titles change only when a server is mounted or removed. */
const TITLES_STALE_MS = 5 * 60_000;

export function toolLabel(toolName: string, t: TFunction, tools: readonly PolicyTool[]): string {
  if (Object.hasOwn(toolNamesEn, toolName)) return t(`chat.toolName.${toolName}`);
  const browser = browserWords(toolName);
  if (browser !== null) return t(`browserLive.step.${browser}`);
  const title = tools.find((tool) => tool.name === toolName)?.title;
  return title !== undefined && title !== '' ? title : toolName;
}

/** The MCP server a tool belongs to, by its name on the connectors' page, else by its part of the
 *  tool's name; undefined for a built-in. */
export function serverLabel(
  toolName: string,
  language: string,
  tools: readonly PolicyTool[],
): string | undefined {
  const at = toolName.indexOf('__');
  if (at <= 0) return undefined;
  const prefix = toolName.slice(0, at + 2);
  const server = tools.find((tool) => tool.name.startsWith(prefix))?.server;
  const name = language.startsWith('it') ? server?.it : server?.en;
  return name === undefined || name === '' ? toolName.slice(0, at) : name;
}

export function useServerLabel(): (toolName: string) => string | undefined {
  const { i18n } = useTranslation();
  const { data } = usePolicyTools({ staleTime: TITLES_STALE_MS });
  return (toolName) => serverLabel(toolName, i18n.language, data ?? []);
}

export function useToolLabel(): (toolName: string) => string {
  const { t } = useTranslation();
  const { data } = usePolicyTools({ staleTime: TITLES_STALE_MS });
  return (toolName) => toolLabel(toolName, t, data ?? []);
}
