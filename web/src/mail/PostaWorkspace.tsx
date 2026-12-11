import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { SURFACE_LOADING } from '@/shell/modes';

// Gofer's web client, served on the cockpit's own origin under /MailClient/, where Caddy's
// forward_auth signs the cockpit's person into it. It runs as cockpit code (spec section 10), so
// the frame has no sandbox: its containment is basepath.js, which keeps every request under
// /MailClient/, and Gofer's own sandbox around message bodies.
//
// The frame mounts on the first visit and then stays, hidden while another mode shows, so a
// half-written draft or an open message survives a trip to Chat and back.
export function PostaWorkspace({ active }: { readonly active: boolean }) {
  const { t } = useTranslation();
  const [opened, setOpened] = useState(active);
  const [loaded, setLoaded] = useState(false);
  if (active && !opened) setOpened(true);
  if (!opened) return null;

  return (
    <div className={active ? 'relative h-full min-h-0 min-w-0' : 'hidden'}>
      {!loaded && (
        <div
          role="status"
          className="absolute inset-0 grid place-items-center bg-bg text-sm text-text-muted"
        >
          {t(SURFACE_LOADING.posta)}
        </div>
      )}
      <iframe
        src="/MailClient/"
        title={t('shell.modes.posta')}
        allow="clipboard-read; clipboard-write"
        className="block h-full w-full border-0 bg-bg"
        onLoad={() => {
          setLoaded(true);
        }}
      />
    </div>
  );
}
