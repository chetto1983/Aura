import {
  Brain,
  Clapperboard,
  FilePen,
  FileText,
  Globe,
  Handshake,
  Image,
  Mail,
  MessageCircle,
  Plug,
  Presentation,
  Table2,
  type LucideIcon,
} from 'lucide-react';
import type { ConnectorState, ConnectorTool, McpProbeResult, McpServerRow } from '../mcpApi';

// What a person sees of a connector: its name, one sentence, a drawing and a state in words. The
// words and the drawing's name come from the server, the same way for every connector.

/** The drawings the catalogue names (internal/mcp/manager/catalog_words.go). */
export const CONNECTOR_ICONS: Readonly<Record<string, LucideIcon>> = {
  mail: Mail,
  handshake: Handshake,
  'message-circle': MessageCircle,
  globe: Globe,
  brain: Brain,
  'table-2': Table2,
  'file-pen': FilePen,
  presentation: Presentation,
  'file-text': FileText,
  image: Image,
  clapperboard: Clapperboard,
};

export const STATE_LABEL_KEYS: Readonly<Record<ConnectorState, string>> = {
  ready: 'governance.mcp.state.ready',
  connected: 'governance.mcp.state.connected',
  sign_in: 'governance.mcp.state.signIn',
  asleep: 'governance.mcp.state.asleep',
  starting: 'governance.mcp.state.starting',
  off: 'governance.mcp.state.off',
  error: 'governance.mcp.state.error',
};

export function connectorView(
  row: McpServerRow,
  language: string,
): { readonly name: string; readonly about: string; readonly icon: LucideIcon } {
  const lang = language.startsWith('it') ? 'it' : 'en';
  const icon = row.icon ?? '';
  const title = row.title?.[lang] ?? '';
  return {
    name: title === '' ? row.name : title,
    about: row.about?.[lang] ?? '',
    icon: (Object.hasOwn(CONNECTOR_ICONS, icon) ? CONNECTOR_ICONS[icon] : undefined) ?? Plug,
  };
}

/** What a tool is called: its server's words, else its name made readable. */
export function toolName({ name, title }: ConnectorTool): string {
  if (title.trim() !== '') return title;
  const words = name.replaceAll('_', ' ').trim();
  return words.charAt(0).toUpperCase() + words.slice(1);
}

/** The words for a row's state: its look's answer, "checking" until there is one. A look that
 * failed, or a state this build does not know, reads as not responding. */
export function stateLabelKey(probe: McpProbeResult | undefined, failed: boolean): string {
  if (failed) return STATE_LABEL_KEYS.error;
  if (probe === undefined) return 'governance.mcp.status.checking';
  const state = probe.state;
  return state !== undefined && Object.hasOwn(STATE_LABEL_KEYS, state)
    ? STATE_LABEL_KEYS[state]
    : STATE_LABEL_KEYS.error;
}

const NOT_USED: ReadonlySet<string> = new Set(['disabled', 'blocked', 'left_out']);

/** A connector Aura does not use (switched off, blocked, left out of the profile) is one to add. */
export function isOff(row: McpServerRow): boolean {
  return NOT_USED.has(row.startupState);
}
