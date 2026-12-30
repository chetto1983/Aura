import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NoPaper } from './PaperPicture';
import type { PdfFailure } from './pdfView';
import { PreviewLoading } from '@/chat/artifacts/renderers/PreviewStatus';

/**
 * A PDF as paper: the page at the width it is given, with no toolbar. The picture the library keeps
 * of the first page stands there until the page itself is drawn. One mount shows one file.
 */
export function PdfPaper({
  url,
  picture,
  download,
  fileName,
}: {
  readonly url: string;
  readonly picture: string;
  readonly download: string;
  readonly fileName: string;
}) {
  const { t } = useTranslation();
  const box = useRef<HTMLDivElement>(null);
  const [state, setState] = useState<'opening' | 'drawn' | PdfFailure>('opening');
  const [pictured, setPictured] = useState(true);
  useEffect(() => {
    let left = false;
    let close: (() => void) | undefined;
    import('./pdfView')
      .then(({ showPdf }) => {
        if (left || !box.current) return;
        close = showPdf({
          container: box.current,
          url,
          onDrawn: () => {
            setState('drawn');
          },
          onFailed: setState,
        });
      })
      .catch(() => {
        if (!left) setState('broken');
      });
    return () => {
      left = true;
      close?.();
    };
  }, [url]);
  if (state !== 'opening' && state !== 'drawn') {
    return (
      <NoPaper
        text={t(`documents.detail.paper.${state}`)}
        download={state === 'gone' ? undefined : download}
        fileName={fileName}
      />
    );
  }
  return (
    <div className="relative h-full">
      <div
        ref={box}
        role="region"
        aria-label={t('documents.detail.paper.label')}
        // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- a box that scrolls takes the arrow keys only with the focus
        tabIndex={0}
        className="absolute inset-0 touch-pan-x touch-pan-y overflow-auto outline-none [scrollbar-gutter:stable] focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
      >
        <div className="pdfViewer px-6 pt-3 pb-6" />
      </div>
      {state === 'opening' && (
        <div className="pointer-events-none absolute inset-0 overflow-hidden px-6 pt-3">
          {pictured ? (
            <img
              src={picture}
              alt=""
              onError={() => {
                setPictured(false);
              }}
              className="mx-auto w-full max-w-[820px] bg-white shadow-lg"
            />
          ) : (
            <PreviewLoading />
          )}
        </div>
      )}
    </div>
  );
}
