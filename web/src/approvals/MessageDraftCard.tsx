import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { MessageCircle, ShieldCheck } from 'lucide-react';
import type { MessageDraft, ResolveMessageDraft } from './useThreadMessageDrafts';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';

// The review of a scheduled message; one that goes at once is an ordinary approval. Layout adapted
// from Tool UI's MIT-licensed message-draft card. Aura keeps the editable state local and delegates
// the decision to its owner-scoped API.
function value(raw: unknown): string {
  return typeof raw === 'string' ? raw : '';
}

export interface MessageDraftCardProps {
  readonly draft: MessageDraft;
  readonly busy: boolean;
  readonly onResolve: (input: ResolveMessageDraft) => Promise<unknown>;
}

export function MessageDraftCard({ draft, busy, onResolve }: MessageDraftCardProps) {
  const { t, i18n } = useTranslation();
  const args = draft.arguments;
  const [recipient, setRecipient] = useState(value(args.recipient));
  const [message, setMessage] = useState(value(args.message));
  const [error, setError] = useState('');
  const editable = draft.status === 'pending';
  const destination = recipient.trim();
  const sendAt =
    draft.send_at === undefined
      ? ''
      : new Intl.DateTimeFormat(i18n.language, { dateStyle: 'medium', timeStyle: 'short' }).format(
          new Date(draft.send_at),
        );

  async function resolve(input: ResolveMessageDraft) {
    setError('');
    try {
      await onResolve(input);
    } catch {
      setError(t('messageDraft.error'));
    }
  }

  function submit() {
    if (!editable || busy) return;
    void resolve({ id: draft.id, action: 'send', overrides: { recipient: destination, message } });
  }

  const title = t('messageDraft.whatsappTitle');
  const decline = (
    <Button
      type="button"
      variant="outline"
      disabled={busy}
      onClick={() => void resolve({ id: draft.id, action: 'decline' })}
    >
      {t('messageDraft.decline')}
    </Button>
  );

  return (
    <section
      aria-label={title}
      className="rounded-xl border border-border bg-card px-4 py-3 text-card-foreground shadow-sm"
    >
      <header className="mb-3 flex items-center gap-2 text-sm font-semibold">
        <MessageCircle aria-hidden="true" className="size-4 text-text-muted" />
        <span>{title}</span>
        <ShieldCheck aria-hidden="true" className="ml-auto size-4 text-text-muted" />
      </header>

      {!editable ? (
        <div className="space-y-3">
          <p role="status" className="text-sm text-text-muted">
            {t(`messageDraft.status.${draft.status}`)}
          </p>
          {draft.status !== 'dispatching' && (
            <Button
              type="button"
              disabled={busy}
              onClick={() =>
                void resolve({
                  id: draft.id,
                  action:
                    draft.status === 'declined' || draft.status === 'expired' ? 'decline' : 'send',
                })
              }
            >
              {t('messageDraft.continue')}
            </Button>
          )}
        </div>
      ) : draft.send_at === undefined ? (
        <div className="space-y-3 text-sm">
          <p className="wrap-anywhere">
            <span className="text-text-muted">{t('messageDraft.recipient')}:</span>{' '}
            {value(args.recipient)}
          </p>
          <p className="whitespace-pre-wrap wrap-anywhere">{value(args.message)}</p>
          <p className="text-xs text-text-muted">{t('messageDraft.retired')}</p>
          <div className="flex justify-end">{decline}</div>
        </div>
      ) : (
        <form
          onSubmit={(event) => {
            event.preventDefault();
            submit();
          }}
          className="space-y-3"
        >
          <div className="space-y-1">
            <Label htmlFor={`draft-recipient-${draft.id}`}>{t('messageDraft.recipient')}</Label>
            <Input
              id={`draft-recipient-${draft.id}`}
              value={recipient}
              onChange={(event) => {
                setRecipient(event.target.value);
              }}
              required
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor={`draft-message-${draft.id}`}>{t('messageDraft.body')}</Label>
            <Textarea
              id={`draft-message-${draft.id}`}
              value={message}
              onChange={(event) => {
                setMessage(event.target.value);
              }}
              required
            />
          </div>
          {value(args.quoted_sender_jid) && (
            <p className="wrap-anywhere text-xs text-text-muted">
              {t('messageDraft.quotedSender')}: {value(args.quoted_sender_jid)}
            </p>
          )}
          {value(args.quoted_message_id) && (
            <p className="wrap-anywhere text-xs text-text-muted">
              {t('messageDraft.quotedMessageId')}: {value(args.quoted_message_id)}
            </p>
          )}
          {value(args.quoted_content) && (
            <p className="whitespace-pre-wrap wrap-anywhere text-xs text-text-muted">
              {t('messageDraft.quoted')}: {value(args.quoted_content)}
            </p>
          )}
          <p className="text-xs font-medium text-text">
            {t('messageDraft.sendAt', { time: sendAt })}
          </p>
          <p className="text-xs text-text-muted">{t('messageDraft.sendTo', { destination })}</p>
          <div className="flex flex-wrap justify-end gap-2">
            {decline}
            <Button type="submit" disabled={busy || destination.length === 0}>
              {busy ? t('messageDraft.sending') : t('messageDraft.approveScheduled')}
            </Button>
          </div>
        </form>
      )}
      {error && (
        <p role="alert" className="mt-2 text-sm text-destructive">
          {error}
        </p>
      )}
    </section>
  );
}
