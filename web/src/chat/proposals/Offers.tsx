import { useId, useState, type MouseEvent } from 'react';
import { useTranslation } from 'react-i18next';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { Calendar, ChevronDown, FileText, Mail, MessageSquare, SquareCheck } from 'lucide-react';
import { sendToChat } from '../composer/chatSender';
import { EmptyThreadStarters } from '../EmptyThreadStarters';
import { giveBackUnsent } from '../unsentText';
import type { Proposal } from './proposalsApi';
import { useProposals } from './useProposals';
import { Button } from '@/components/ui/button';

const ICONS: Readonly<Record<string, typeof Mail>> = {
  mail: Mail,
  calendar: Calendar,
  task: SquareCheck,
  chat: MessageSquare,
  document: FileText,
};

interface OffersProps {
  readonly threadId: string;
  /** The history is read and the end of the chat is on screen: nothing of them beside old turns. */
  readonly shown: boolean;
  readonly messages: readonly ThreadMessageLike[];
  /** The chat takes no message now: a card waits, or Stop is at work. */
  readonly locked: boolean;
  readonly onRequestDraftPrompt: (text: string) => void;
  /** Gives the message box the focus that was on an offer now gone. */
  readonly onFocusBox: () => void;
}

/** What a tap says for the person. A stranger's mail may have shaped a proposal, so it is the words
 * its row draws and nothing more; the « keeps it from being read as a composer's command. */
const wordsOf = ({ title, reason, button }: Proposal) => `«${title}»\n${reason}\n\n${button}`;

/** The person's last message, as far as the chat on screen holds, and when it was written; 0 when it
 * holds nothing of theirs. The id stays when the history is read again, the time does not: the
 * device's gives way to the server's. */
function lastAsked(messages: readonly ThreadMessageLike[]) {
  const last = messages.findLast((m) => m.role === 'user');
  const at = last?.metadata?.custom?.at;
  return { id: last?.id, at: typeof at === 'number' ? at : 0 };
}

/** Sends `words` as a message of the person's, by the composer's own rules; what the chat does not
 * take, or does not get to Aura, stays in its box. */
function say(threadId: string, words: string) {
  const back = () => {
    giveBackUnsent(threadId, words);
  };
  if (!sendToChat(words, back)) back();
}

/** Passes the keyboard's focus on from a row about to go. The neighbour gets it on "Non ora", where
 * an Enter still held down starts nothing. */
function handOnFocus(row: HTMLElement | null, onNoneLeft: () => void) {
  if (!row?.querySelector(':focus-visible')) return;
  const neighbour = row.nextElementSibling ?? row.previousElementSibling;
  if (neighbour === null) onNoneLeft();
  else neighbour.querySelector<HTMLElement>('button:last-of-type')?.focus();
}

/** What Aura would start from today, under the last message of the main chat; in an empty one with
 * nothing to offer, the four starters. Once the person has written after the look that made them,
 * what is left is one line that opens it again. */
export function Offers({
  threadId,
  shown,
  messages,
  locked,
  onRequestDraftPrompt,
  onFocusBox,
}: OffersProps) {
  const { t } = useTranslation();
  const empty = messages.length === 0;
  const { items, lookedAt, leaving, failed, leave, remove } = useProposals(shown, empty);
  const asked = lastAsked(messages);
  // Opened again after this message of theirs: the next one folds it anew.
  const [openedAfter, setOpenedAfter] = useState<string>();
  const listId = useId();

  if (!shown || items === undefined) return null;
  if (items === null || items.length === 0) {
    return empty ? <EmptyThreadStarters onRequestDraftPrompt={onRequestDraftPrompt} /> : null;
  }
  const folded = asked.at > lookedAt;
  const open = !folded || openedAfter === asked.id;

  const start = async (item: Proposal, row: HTMLElement | null) => {
    if (locked || !(await leave(item.id))) return;
    if (row?.querySelector(':focus-visible')) onFocusBox();
    remove(item.id);
    say(threadId, wordsOf(item));
  };
  const setAside = async (item: Proposal, row: HTMLElement | null) => {
    if (!(await leave(item.id))) return;
    handOnFocus(row, onFocusBox);
    remove(item.id);
  };

  return (
    <div className="mx-auto w-full max-w-[42.5rem]">
      {folded ? (
        <Button
          type="button"
          variant="ghost"
          className="h-auto min-h-[44px] max-w-full gap-2 px-2 text-start text-[0.9375rem] font-normal whitespace-normal text-text-muted"
          aria-expanded={open}
          aria-controls={open ? listId : undefined}
          onClick={() => {
            setOpenedAfter(open ? undefined : asked.id);
          }}
        >
          {t('chat.empty.thread.proposals.folded', { count: items.length })}
          <ChevronDown aria-hidden="true" className={open ? 'size-4 rotate-180' : 'size-4'} />
        </Button>
      ) : (
        <p className="mb-2 text-[0.9375rem] text-text-muted">
          {t('chat.empty.thread.proposals.today')}
        </p>
      )}
      {open ? (
        <ul
          id={listId}
          aria-label={t('chat.empty.suggestionsLabel')}
          className="@container w-full divide-y divide-border overflow-hidden rounded-[18px] border border-border bg-surface text-start"
        >
          {items.map((item) => (
            <Row
              key={item.id}
              item={item}
              busy={leaving}
              locked={locked}
              failed={failed === item.id}
              onStart={(row) => void start(item, row)}
              onSetAside={(row) => void setAside(item, row)}
            />
          ))}
        </ul>
      ) : null}
    </div>
  );
}

type RowAction = (row: HTMLElement | null) => void;

// The second click of a double tap lands on whichever row moved up under the finger.
const once = (action: RowAction) => (event: MouseEvent<HTMLElement>) => {
  if (event.detail < 2) action(event.currentTarget.closest('li'));
};

function Row({
  item,
  busy,
  locked,
  failed,
  onStart,
  onSetAside,
}: {
  readonly item: Proposal;
  /** A leave is unanswered. The buttons keep the focus, which `disabled` would drop. */
  readonly busy: boolean;
  /** The chat takes no message: the row can only be set aside. */
  readonly locked: boolean;
  readonly failed: boolean;
  readonly onStart: RowAction;
  readonly onSetAside: RowAction;
}) {
  const { t } = useTranslation();
  const titleId = useId();
  const Icon = ICONS[item.icon] ?? MessageSquare;
  return (
    <li className="grid grid-cols-[1.5rem_minmax(0,1fr)] gap-x-3 gap-y-0.5 px-3.5 pt-3 pb-1.5 wrap-anywhere @xl:grid-cols-[1.5rem_minmax(0,1fr)_auto] @xl:items-center @xl:px-4 @xl:py-3">
      <Icon aria-hidden="true" className="mt-px size-6 self-start text-accent-text" />
      <p id={titleId} className="leading-snug font-semibold text-text">
        {item.title}
      </p>
      <p className="col-start-2 text-[0.9375rem] leading-snug text-text-muted">{item.reason}</p>
      <div className="col-start-2 mt-1 flex flex-wrap items-center justify-between gap-x-3 @xl:col-start-3 @xl:row-span-2 @xl:row-start-1 @xl:mt-0 @xl:flex-nowrap">
        {/* The pill is drawn inside a button a finger can hit. */}
        <Button
          type="button"
          variant="ghost"
          className="group h-auto min-h-[44px] max-w-full rounded-full p-0 text-start whitespace-normal hover:bg-transparent aria-disabled:opacity-60"
          aria-disabled={busy || locked}
          aria-describedby={titleId}
          onClick={once(onStart)}
        >
          <span className="flex min-h-9 items-center rounded-full bg-accent px-4 py-1 font-semibold text-[0.9375rem] text-accent-text group-hover:bg-accent-pressed">
            {item.button}
          </span>
        </Button>
        <Button
          type="button"
          variant="ghost"
          className="min-w-[44px] px-1 text-[0.9375rem] font-normal text-text-faint aria-disabled:opacity-60"
          aria-disabled={busy}
          aria-describedby={titleId}
          onClick={once(onSetAside)}
        >
          {t('chat.empty.thread.proposals.notNow')}
        </Button>
      </div>
      {failed ? (
        <p role="alert" className="col-start-2 pb-1.5 text-[0.9375rem] leading-snug text-danger">
          {t('settings.security.totp.actionFailed')}
        </p>
      ) : null}
    </li>
  );
}
