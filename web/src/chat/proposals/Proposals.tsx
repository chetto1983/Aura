import { useId, type MouseEvent, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Calendar, FileText, Mail, MessageSquare, SquareCheck } from 'lucide-react';
import { EmptyThreadStarters } from '../EmptyThreadStarters';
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

interface EmptyChatProps {
  readonly threadId: string;
  /** False while the thread's history loads, or when it brought messages. */
  readonly historyReady: boolean;
  /** Sends a proposal as the person's own words. */
  readonly onStart: (words: string) => void;
  readonly onRequestDraftPrompt: (text: string) => void;
  /** The focus was on the last proposal, and it is gone. */
  readonly onNoneLeft: () => void;
}

/** What a tap says for the person. A stranger's mail may have shaped a proposal, so it is the words
 * its row draws and nothing more; the « keeps it from being read as a composer's command. */
const wordsOf = ({ title, reason, button }: Proposal) => `«${title}»\n${reason}\n\n${button}`;

/** Passes the keyboard's focus on from a row about to go. The neighbour gets it on "Non ora", where
 * an Enter still held down starts nothing. */
function handOnFocus(row: HTMLElement | null, onNoneLeft: () => void) {
  if (!row?.querySelector(':focus-visible')) return;
  const neighbour = row.nextElementSibling ?? row.previousElementSibling;
  if (neighbour === null) onNoneLeft();
  else neighbour.querySelector<HTMLElement>('button:last-of-type')?.focus();
}

/** The empty chat: what Aura would start from, else the four starters. */
export function EmptyChat(props: EmptyChatProps) {
  const { t } = useTranslation();
  if (!props.historyReady) return <Frame line={t('chat.empty.thread.body')} />;
  return <Opening key={props.threadId} {...props} />;
}

function Opening({ threadId, onStart, onRequestDraftPrompt, onNoneLeft }: EmptyChatProps) {
  const { t } = useTranslation();
  const { items, leaving, failed, leave, remove } = useProposals(threadId);

  if (items === undefined) return <Frame line={' '} />;
  if (items === null || items.length === 0) {
    return (
      <Frame
        line={t(items === null ? 'chat.empty.thread.body' : 'chat.empty.thread.proposals.none')}
      >
        <EmptyThreadStarters onRequestDraftPrompt={onRequestDraftPrompt} />
      </Frame>
    );
  }
  const start = async (item: Proposal) => {
    if (await leave(item.id)) onStart(wordsOf(item));
  };
  const setAside = async (item: Proposal, row: HTMLElement | null) => {
    if (!(await leave(item.id))) return;
    handOnFocus(row, onNoneLeft);
    remove(item.id);
  };
  return (
    <Frame top line={t('chat.empty.thread.proposals.today')}>
      <ul
        aria-label={t('chat.empty.suggestionsLabel')}
        className="@container w-full max-w-[42.5rem] divide-y divide-border overflow-hidden rounded-[18px] border border-border bg-surface text-start"
      >
        {items.map((item) => (
          <Row
            key={item.id}
            item={item}
            busy={leaving}
            failed={failed === item.id}
            onStart={() => void start(item)}
            onSetAside={(row) => void setAside(item, row)}
          />
        ))}
      </ul>
    </Frame>
  );
}

function Frame({
  line,
  top = false,
  children,
}: {
  readonly line: string;
  readonly top?: boolean;
  readonly children?: ReactNode;
}) {
  const { t } = useTranslation();
  return (
    <div
      className={`flex min-h-full flex-col items-center px-1 text-center ${top ? '' : 'justify-center py-6'}`}
    >
      <h2 className="font-display text-[1.75rem] leading-tight font-semibold text-text">
        {t('chat.empty.thread.heading')}
      </h2>
      <p className="mt-1 mb-3 max-w-sm text-base text-text-muted">{line}</p>
      {children}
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
  failed,
  onStart,
  onSetAside,
}: {
  readonly item: Proposal;
  /** A leave is unanswered. The buttons keep the focus, which `disabled` would drop. */
  readonly busy: boolean;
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
          aria-disabled={busy}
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
