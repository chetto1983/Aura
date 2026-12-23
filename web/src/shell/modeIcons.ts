import {
  Clapperboard,
  ContactRound,
  FileText,
  Mail,
  MessageSquareText,
  Network,
  Settings,
  ShieldCheck,
  SquareKanban,
} from 'lucide-react';
import type { SurfaceIntent } from './modes';

export const MODE_ICONS = {
  chat: MessageSquareText,
  posta: Mail,
  board: SquareKanban,
  crm: ContactRound,
  studio: Clapperboard,
  graph: Network,
  governance: ShieldCheck,
  documents: FileText,
  settings: Settings,
} as const satisfies Record<SurfaceIntent, typeof MessageSquareText>;
