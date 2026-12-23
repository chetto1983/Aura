import { useEffect, useId, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { turnOnPush, type PushSupport } from '../settings/notifications/pushDevice';
import { PUSH_SUPPORT_KEY, usePushSupport } from '../settings/notifications/usePushSupport';
import { Spinner } from '@/components/Spinner';
import { Button } from '@/components/ui/button';

// NotifyOffer asks, above the composer, whether this device should be told when Aura waits. It shows
// once a card or a question was raised in this browser, and never while one waits.

const RAISED_KEY = 'aura.push.offer.raised';
const LATER_KEY = 'aura.push.offer.later';

// A storage that refuses costs only the memory across starts.
function kept(key: string): boolean {
  try {
    return localStorage.getItem(key) !== null;
  } catch {
    return false;
  }
}

function keep(key: string): void {
  try {
    localStorage.setItem(key, '1');
  } catch {
    // Nothing to do about it.
  }
}

export function NotifyOffer({ waiting }: { readonly waiting: boolean }) {
  const { t } = useTranslation();
  const questionId = useId();
  const queryClient = useQueryClient();
  const [raised, setRaised] = useState(() => kept(RAISED_KEY));
  const [dismissed, setDismissed] = useState(false);
  const [turning, setTurning] = useState(false);
  const [failed, setFailed] = useState(false);
  if (waiting && !raised) setRaised(true);
  const later = dismissed || kept(LATER_KEY);
  // Reading a device that is on saves it again, and there is nothing to offer it.
  const isOn = queryClient.getQueryData(PUSH_SUPPORT_KEY) === 'on';
  const support = usePushSupport({
    enabled: raised && !later && !waiting && !isOn,
    refetchOnWindowFocus: !turning,
  }).data;

  useEffect(() => {
    if (waiting) keep(RAISED_KEY);
  }, [waiting]);

  // Called from the press with nothing awaited before turnOnPush: a browser asks the permission
  // only inside one.
  async function accept() {
    setTurning(true);
    setFailed(false);
    void queryClient.cancelQueries({ queryKey: PUSH_SUPPORT_KEY });
    try {
      const next = await turnOnPush();
      queryClient.setQueryData<PushSupport | null>(PUSH_SUPPORT_KEY, next);
    } catch {
      setFailed(true);
      await queryClient.invalidateQueries({ queryKey: PUSH_SUPPORT_KEY });
    }
    setTurning(false);
  }

  if (!raised || waiting || later || support !== 'ready') return null;
  return (
    <section
      aria-labelledby={questionId}
      className="mx-3 flex flex-wrap items-center gap-2 rounded-md border border-border-strong bg-surface-2 px-3 py-2 sm:mx-4"
    >
      <p id={questionId} className="min-w-0 flex-[1_1_16rem] text-[13px] leading-snug text-text">
        {t('settings.push.offer.question')}
      </p>
      <div className="ml-auto flex gap-2">
        <Button
          type="button"
          variant="ghost"
          size="sm"
          disabled={turning}
          onClick={() => {
            keep(LATER_KEY);
            setDismissed(true);
          }}
        >
          {t('settings.push.offer.later')}
        </Button>
        <Button
          type="button"
          size="sm"
          disabled={turning}
          aria-busy={turning}
          onClick={() => void accept()}
        >
          {turning ? <Spinner /> : null}
          {t('settings.push.offer.accept')}
        </Button>
      </div>
      {failed ? (
        <p role="alert" className="basis-full text-[13px] text-danger">
          {t('settings.push.error')}
        </p>
      ) : null}
    </section>
  );
}
