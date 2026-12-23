import { useEffect, useId, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import {
  cardWasRaised,
  keepCardRaised,
  keepOfferRefused,
  offerWasRefused,
} from '../settings/notifications/offerMemory';
import { turnOnPush, type PushSupport } from '../settings/notifications/pushDevice';
import { PUSH_SUPPORT_KEY, usePushSupport } from '../settings/notifications/usePushSupport';
import { Spinner } from '@/components/Spinner';
import { Button } from '@/components/ui/button';

// NotifyOffer asks, above the composer, whether this device should be told when Aura waits. It shows
// once a card or a question was raised in this browser, and never while one waits or may be on its
// way.

/** A temporary tunnel's address: the phone refuses notifications there and then calls the site
 * unsafe (measured 2026-12-23), so the offer is made from the person's own hostname only. */
const isTemporaryAddress = () => window.location.hostname.endsWith('.trycloudflare.com');

interface NotifyOfferProps {
  /** A card or a question waits. */
  readonly waiting: boolean;
  /** One may still arrive: a run is in progress, or the thread is not read yet. */
  readonly unsettled: boolean;
  /** A press made the offer leave, and its buttons with it. */
  readonly onLeft: () => void;
}

export function NotifyOffer({ waiting, unsettled, onLeft }: NotifyOfferProps) {
  const { t } = useTranslation();
  const questionId = useId();
  const queryClient = useQueryClient();
  const [raised, setRaised] = useState(cardWasRaised);
  const [dismissed, setDismissed] = useState(false);
  const [turning, setTurning] = useState(false);
  const [failed, setFailed] = useState(false);
  const [unanswered, setUnanswered] = useState(false);
  if (waiting && !raised) setRaised(true);
  const hidden =
    !raised || waiting || unsettled || dismissed || offerWasRefused() || isTemporaryAddress();
  // Reading a device that is on saves it again, and there is nothing to offer it.
  const isOn = queryClient.getQueryData(PUSH_SUPPORT_KEY) === 'on';
  const support = usePushSupport({
    enabled: !hidden && !isOn,
    refetchOnWindowFocus: !turning,
  }).data;

  useEffect(() => {
    if (waiting) keepCardRaised();
  }, [waiting]);

  // Called from the press with nothing awaited before turnOnPush: a browser asks the permission
  // only inside one.
  async function accept() {
    setTurning(true);
    setFailed(false);
    setUnanswered(false);
    void queryClient.cancelQueries({ queryKey: PUSH_SUPPORT_KEY });
    try {
      const next = await turnOnPush();
      queryClient.setQueryData<PushSupport | null>(PUSH_SUPPORT_KEY, next);
      if (next !== 'ready') onLeft();
      // An on that an off cancelled ends `ready` too, with the question already answered.
      else if (Notification.permission !== 'granted') setUnanswered(true);
    } catch {
      setFailed(true);
      await queryClient.invalidateQueries({ queryKey: PUSH_SUPPORT_KEY });
    }
    setTurning(false);
  }

  if (hidden || support !== 'ready') return null;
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
            keepOfferRefused();
            setDismissed(true);
            onLeft();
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
      {unanswered ? (
        <p role="status" className="basis-full text-[13px] text-text-muted">
          {t('settings.push.unanswered')}
        </p>
      ) : null}
      {failed ? (
        <p role="alert" className="basis-full text-[13px] text-danger">
          {t('settings.push.error')}
        </p>
      ) : null}
    </section>
  );
}
