import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { sendJSON, getJSON } from '../api/json';
import { Button } from '@/components/ui/button';

interface ImageState {
  readonly present: boolean;
  readonly pulling: boolean;
  readonly done?: number;
  readonly total?: number;
  readonly reason?: string;
  /** The server's own words. */
  readonly error?: string;
  /** The image could not be asked about at all. */
  readonly failed?: boolean;
}

const imagePath = '/api/governance/sign-in/image';

export function SignInImageGate({
  onReady,
  onPaste,
  onProblem,
}: {
  readonly onReady: () => void;
  readonly onPaste: () => void;
  /** The server's own words for why the download failed, for the technical details. */
  readonly onProblem?: (reason: string) => void;
}) {
  const { t } = useTranslation();
  const [image, setImage] = useState<ImageState>({ present: false, pulling: false });
  const [pending, setPending] = useState(false);
  const sequence = useRef(0);
  const notified = useRef(false);
  useEffect(() => {
    let active = true;
    const controller = new AbortController();
    const check = async () => {
      const request = ++sequence.current;
      try {
        const state = await getJSON<ImageState>(imagePath, controller.signal);
        if (!active || request !== sequence.current) return;
        setImage(state);
        if (state.present && !notified.current) {
          notified.current = true;
          onReady();
        }
      } catch {
        if (active && request === sequence.current) {
          setImage({ present: false, pulling: false, failed: true });
        }
      }
    };
    void check();
    const timer = window.setInterval(() => {
      if (!notified.current) void check();
    }, 1500);
    return () => {
      active = false;
      controller.abort();
      window.clearInterval(timer);
    };
  }, [onReady]);

  useEffect(() => {
    onProblem?.(image.error ?? '');
  }, [image.error, onProblem]);

  const download = async () => {
    const request = ++sequence.current;
    setPending(true);
    try {
      const state = await sendJSON<ImageState>('POST', imagePath, {});
      if (request === sequence.current) setImage(state);
    } catch {
      if (request === sequence.current) setImage({ present: false, pulling: false, failed: true });
    } finally {
      setPending(false);
    }
  };
  const progress = image.total
    ? Math.min(100, Math.floor((100 * (image.done ?? 0)) / image.total))
    : 0;
  return (
    <div className="flex flex-col gap-2">
      <p className="text-base text-text">{t('signIn.imageSize')}</p>
      {image.pulling ? (
        <progress
          aria-label={t('signIn.imageProgress')}
          aria-valuenow={progress}
          value={progress}
          max={100}
          className="w-full"
        />
      ) : (
        <Button
          type="button"
          className="self-start text-[0.9rem]"
          disabled={pending || image.present}
          onClick={() => {
            void download();
          }}
        >
          {t('signIn.imageDownload')}
        </Button>
      )}
      {image.failed || image.error ? (
        <p role="alert" className="text-[0.9rem] text-danger">
          {t('signIn.imageFailed')}
        </p>
      ) : null}
      <Button type="button" variant="ghost" className="self-start text-[0.9rem]" onClick={onPaste}>
        {t('governance.mcp.account.ownBrowser')}
      </Button>
    </div>
  );
}
