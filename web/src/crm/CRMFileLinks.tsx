import { useEffect, useRef, useState, type MouseEvent, type ReactNode } from 'react';
import { useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { crmFileErrorText } from './crmFileError';
import { freshestMediaLink, mediaLink } from './crmMedia';
import { httpErrorFrom } from '@/api/json';
import { SaveFileLink, SaveFilesBar } from '@/chat/artifacts/SaveFileLink';
import { useShareFiles } from '@/chat/artifacts/useSaveFile';
import { ImageRoot, ImageZoom } from '@/components/image';
import { ToolImage } from '@/components/tool-ui-image';
import { downloadBlob, filenameFromContentDisposition } from '@/lib/download';

interface Wanted {
  readonly link: URL;
  readonly text: string;
  readonly signal: AbortSignal;
}

/** The file a link names, read with the session. An expired address has its note read again, so
 * the next tap finds a new one. */
async function readFile(client: QueryClient, { link, text, signal }: Wanted) {
  const read = client.getQueriesData({ queryKey: ['crm'] }).map(([, data]) => data);
  const res = await fetch(freshestMediaLink(link, read), { credentials: 'same-origin', signal });
  if (!res.ok) {
    const error = await httpErrorFrom(res);
    if (error.reason === 'crm_media_expired') {
      await client.refetchQueries({
        queryKey: ['crm'],
        predicate: (query) => JSON.stringify(query.state.data ?? null).includes(link.pathname),
      });
    }
    throw error;
  }
  return {
    blob: await res.blob(),
    name: filenameFromContentDisposition(res.headers.get('Content-Disposition'), text),
  };
}

interface Picture {
  readonly url: string;
  readonly name: string;
  readonly type: string;
}

/**
 * Opens the CRM file links of what it wraps without leaving the page. A new window is a
 * navigation from outside in the installed app, and the session's Strict cookie is not sent on
 * one: the person lands on sign-in. A document is saved; an image is shown here.
 */
export function CRMFileLinks({ children }: { readonly children: ReactNode }) {
  const { t } = useTranslation();
  const client = useQueryClient();
  // iOS's home-screen app saves through the share sheet, which may ask for a second tap.
  const share = useShareFiles();
  const [picture, setPicture] = useState<Picture>();
  const [drawn, setDrawn] = useState(true);
  // The picture that has loaded, for the status to name.
  const [shown, setShown] = useState<string>();
  // The read under way: a tap on another file drops it.
  const reading = useRef<AbortController>(undefined);
  // The object URL of the file on screen or on its way to the share sheet.
  const [held, setHeld] = useState<string>();
  useEffect(
    () => () => {
      if (held !== undefined) URL.revokeObjectURL(held);
    },
    [held],
  );
  // Only the latest mutation reaches the page: its state, and the callback given to mutate.
  const open = useMutation({ mutationFn: (wanted: Wanted) => readFile(client, wanted) });

  function show({ blob, name }: { blob: Blob; name: string }) {
    const url = URL.createObjectURL(blob);
    // SVG is saved, never drawn, as the chat's previews do.
    if (blob.type.startsWith('image/') && !blob.type.startsWith('image/svg')) {
      setHeld(url);
      setDrawn(true);
      setPicture({ url, name, type: blob.type });
    } else if (share.save([{ href: url, fileName: name, mimeType: blob.type }])) {
      setHeld(url);
      setPicture(undefined);
    } else {
      URL.revokeObjectURL(url);
      downloadBlob(blob, name);
    }
  }

  function onClick(event: MouseEvent<HTMLDivElement>) {
    const anchor = (event.target as Element).closest('a');
    if (anchor === null) return;
    const link = mediaLink(anchor.getAttribute('href') ?? '');
    if (link === undefined) return;
    event.preventDefault();
    if (open.isPending && open.variables.link.href === link.href) return;
    reading.current?.abort();
    reading.current = new AbortController();
    const wanted = { link, text: anchor.textContent, signal: reading.current.signal };
    open.mutate(wanted, { onSuccess: show });
  }

  const appeared = picture !== undefined && drawn && shown === picture.url ? picture.name : '';

  return (
    // The links inside are the controls, by keyboard too: Enter on one is a click.
    // oxlint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions
    <div onClick={onClick}>
      {children}
      {/* Always here, filled later: a status that arrives already full may go unread. */}
      <p role="status" className={open.isPending ? 'text-xs text-text-muted' : 'sr-only'}>
        {open.isPending
          ? t('artifacts.save.preparing')
          : appeared !== '' && t('crm.files.shown', { name: appeared })}
      </p>
      {open.isError && (
        <p role="alert" className="text-xs text-danger">
          {crmFileErrorText(open.error, t)}
        </p>
      )}
      {share.held.state !== 'idle' && (
        // The bar places itself at the foot of the nearest box: this one is its room.
        <div className="relative h-16">
          <SaveFilesBar
            held={share.held}
            onSave={() => {
              share.save(share.held.links);
            }}
          />
        </div>
      )}
      {picture !== undefined && (
        <ImageRoot
          key={picture.url}
          className="mt-2"
          // A long note: the picture lands below the link that asked for it.
          onLoadCapture={(event) => {
            setShown(picture.url);
            event.currentTarget.scrollIntoView({ block: 'nearest' });
          }}
        >
          {drawn && (
            <ImageZoom
              src={picture.url}
              alt={picture.name}
              labels={{
                open: t('media.image.zoom', { name: picture.name }),
                close: t('media.image.close'),
              }}
            >
              <ToolImage
                id={picture.url}
                src={picture.url}
                alt={picture.name}
                onError={() => {
                  setDrawn(false);
                }}
              />
            </ImageZoom>
          )}
          <SaveFileLink
            href={picture.url}
            fileName={picture.name}
            mimeType={picture.type}
            label={t('artifacts.preview.download', { name: picture.name })}
            className="flex min-h-[44px] items-center gap-2 px-3 text-sm break-all text-text"
          />
        </ImageRoot>
      )}
    </div>
  );
}
