import { safeExternalURL } from '../chat/mcpapps/hostProtocol';
import type { GraphNode } from './types';

const SOURCE_LABELS = ['Document', 'Source', 'Chunk'];

/** The web page a source node stands for; null for any other node and for one with no address. */
export function nodeAddress(node: GraphNode): string | null {
  const isSource = (node.labels ?? []).some((label) => SOURCE_LABELS.includes(label));
  return isSource ? safeExternalURL(node.props?.url) : null;
}
