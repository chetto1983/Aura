import { FileText } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';

// 37B plan 07 — the header toggle for the Artefatti panel. The panel's state lives in
// ./useSidePanel and its rendering in ./ChatSidePanel.

// D-01: the header-style doc toggle (the reference's top-right icon). The adjacent share-arrow
// (37F plan 14, `ShareToggle` in `./ShareShell`) now sits beside it: ChatWorkspaceControls mounts
// [VoiceModeToggle, ShareToggle, ArtifactsToggle] in that order in the workspace's normal-flow
// controls row, so all three read as header controls without editing ShellHeader (the app-level
// header) or shifting the chat layout.
export function ArtifactsToggle({
  active,
  onToggle,
}: {
  readonly active: boolean;
  readonly onToggle: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      aria-label={t('artifacts.toggleAria')}
      aria-pressed={active}
      data-active={active}
      data-required-touch-target
      onClick={onToggle}
      className="min-h-[44px] min-w-[44px] rounded-full bg-surface/70 text-text-muted backdrop-blur hover:bg-surface-2 hover:text-text data-[active=true]:bg-surface-2 data-[active=true]:text-accent-text"
    >
      <FileText aria-hidden="true" focusable="false" />
    </Button>
  );
}
