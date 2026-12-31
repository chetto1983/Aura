import { useId, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { ChevronDown } from 'lucide-react';
import { ariaInvalid } from '../a11y/aria';
import { QuestionFooter } from '../questions/QuestionCard';
import { QuestionOptions } from '../questions/QuestionOptions';
import { messageField } from './approvalQuestion';
import {
  failureOf,
  isDestructiveApproval,
  offersOnlyScopes,
  parseOptions,
  parseScopeChoice,
  type ApprovalOption,
} from './approvalState';
import type { ApprovalAnswer } from './useApprovalAnswer';
import type { Approval } from './useApprovals';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
import { cn } from '@/lib/utils';

/**
 * useScopeLabel renders a gateway approval-scope option in the operator's language. The
 * gateway ships a stable code plus an English fallback label; a scope it does not
 * recognise falls back to that label rather than rendering a raw code.
 */
function useScopeLabel(approval: Approval): (option: ApprovalOption) => string {
  const { t } = useTranslation();
  return (option) => {
    const choice = parseScopeChoice(option.value);
    if (choice === null) return option.label;
    if (approval.message !== undefined && choice.scope !== 'once') {
      return t(`approval.message.${choice.scope}`);
    }
    return t(`approval.scope.${choice.scope}`, { subject: choice.subject });
  };
}

interface AnswersProps {
  readonly approval: Approval;
  readonly answer: ApprovalAnswer;
  /** False disables every answer. */
  readonly armed?: boolean;
}

interface ApprovalAnswersProps extends AnswersProps {
  /** Drawn before them: a message's pencil. */
  readonly edit?: ReactNode;
}

/**
 * An approval's answers, as the server offers them: gateway scopes are "once" in one click with
 * the longer ones in a menu; anything else is an ApprovalReply. For a message, once is Send.
 */
export function ApprovalAnswers({ approval, answer, armed = true, edit }: ApprovalAnswersProps) {
  const { t } = useTranslation();
  const scopeLabel = useScopeLabel(approval);
  const labelId = useId();
  const options = parseOptions(approval.options);
  const once = offersOnlyScopes(options)
    ? options.find((option) => parseScopeChoice(option.value)?.scope === 'once')
    : undefined;
  if (once === undefined) {
    return (
      <>
        <span id={labelId} className="sr-only">
          {t('approval.card.freeText')}
        </span>
        <ApprovalReply approval={approval} answer={answer} armed={armed} labelledBy={labelId} />
      </>
    );
  }

  const locked = answer.busy || !armed;
  const variant = isDestructiveApproval(approval) ? 'destructive' : 'default';
  const longer = options.filter((option) => option !== once);
  const onceLabel = approval.message === undefined ? scopeLabel(once) : t('approval.message.send');
  const approve = (option: ApprovalOption, label: string) => {
    answer.submit('accept', option.value, label);
  };
  return (
    <>
      <FailedAnswer error={answer.error} />
      <div className="flex flex-wrap items-center justify-end gap-2">
        {edit}
        <span className="flex flex-wrap items-center justify-end gap-2">
          <DeclineButton approval={approval} answer={answer} disabled={locked} />
          <span className="flex">
            <Button
              type="button"
              variant={variant}
              disabled={locked}
              onClick={() => {
                approve(once, onceLabel);
              }}
              className={cn(
                'rounded-full text-[0.8125rem] focus-visible:z-10',
                longer.length > 0 && 'rounded-e-none',
              )}
            >
              {onceLabel}
            </Button>
            {longer.length > 0 ? (
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    type="button"
                    variant={variant}
                    size="icon"
                    disabled={locked}
                    aria-label={t('approval.scope.more')}
                    className="rounded-s-none rounded-e-full border-s border-bg/30"
                  >
                    <ChevronDown aria-hidden="true" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent
                  align="end"
                  className="max-w-(--radix-dropdown-menu-content-available-width)"
                >
                  {longer.map((option) => (
                    <DropdownMenuItem
                      key={option.value}
                      disabled={locked}
                      onSelect={() => {
                        approve(option, scopeLabel(option));
                      }}
                      className="min-h-11 wrap-anywhere"
                    >
                      {scopeLabel(option)}
                    </DropdownMenuItem>
                  ))}
                </DropdownMenuContent>
              </DropdownMenu>
            ) : null}
          </span>
        </span>
      </div>
    </>
  );
}

interface ApprovalReplyProps extends AnswersProps {
  readonly labelledBy: string;
  /** Drawn beside Decline: a question keeps its Cancel among its answers. */
  readonly cancel?: ReactNode;
}

/**
 * The answer that is not a scope: the options as radio rows with a pill that stays grey until one
 * is chosen, or a free reply when there are none.
 */
export function ApprovalReply({
  approval,
  answer,
  armed = true,
  labelledBy,
  cancel,
}: ApprovalReplyProps) {
  const { t } = useTranslation();
  const scopeLabel = useScopeLabel(approval);
  const fieldId = useId();
  const [freeText, setFreeText] = useState('');
  // An index, not a value: nothing makes two options' values distinct.
  const [chosen, setChosen] = useState<number | null>(null);
  const options = parseOptions(approval.options);
  const choosing = options.length > 0;
  const chosenOption = chosen === null ? undefined : options[chosen];
  const locked = answer.busy || !armed;

  function reply() {
    if (!choosing) answer.submit('accept', freeText, freeText.trim());
    else if (chosenOption !== undefined) {
      answer.submit('accept', chosenOption.value, scopeLabel(chosenOption));
    }
  }

  return (
    <>
      {choosing ? (
        <QuestionOptions
          labelledBy={labelledBy}
          options={options.map((option, index) => ({
            id: String(index),
            label: scopeLabel(option),
          }))}
          mode="single"
          selected={new Set(chosen === null ? [] : [String(chosen)])}
          disabled={locked}
          onToggle={(id) => {
            setChosen(Number(id));
          }}
          onSubmit={reply}
        />
      ) : (
        <div className="flex flex-col gap-1">
          <Label htmlFor={fieldId} className="text-[0.75rem] font-normal text-text-muted">
            {t('approval.card.freeText')}
          </Label>
          <Textarea
            id={fieldId}
            value={freeText}
            disabled={locked}
            onChange={(event) => {
              setFreeText(event.target.value);
            }}
            placeholder={t('approval.card.freeTextPlaceholder')}
            rows={2}
            aria-invalid={ariaInvalid(answer.error !== null && freeText.trim().length === 0)}
            className="resize-y bg-surface text-sm"
          />
        </div>
      )}
      <FailedAnswer error={answer.error} />
      <QuestionFooter>
        <div className="flex flex-wrap items-center gap-2">
          <DeclineButton approval={approval} answer={answer} disabled={locked} />
          {cancel}
        </div>
        <Button
          type="button"
          variant={isDestructiveApproval(approval) ? 'destructive' : 'default'}
          disabled={locked || (choosing && chosenOption === undefined)}
          onClick={reply}
          className="rounded-full text-[0.8125rem]"
        >
          {t('approval.card.answer')}
        </Button>
      </QuestionFooter>
    </>
  );
}

interface DeclineButtonProps {
  readonly approval: Approval;
  readonly answer: ApprovalAnswer;
  readonly disabled: boolean;
}

function DeclineButton({ approval, answer, disabled }: DeclineButtonProps) {
  const { t } = useTranslation();
  return (
    <Button
      type="button"
      variant="ghost"
      disabled={disabled}
      onClick={() => {
        answer.submit('decline');
      }}
      className="px-3 text-[0.8125rem] text-text-muted hover:text-text"
    >
      {t(approval.message === undefined ? 'approval.card.decline' : 'approval.message.decline')}
    </Button>
  );
}

export function FailedAnswer({ error }: { readonly error: Error | null }) {
  const { t } = useTranslation();
  if (error === null) return null;
  const { words, field } = failureOf(error);
  return (
    <CardAlert>{field === '' ? t(words) : `${messageField(field, t)}: ${t(words)}`}</CardAlert>
  );
}

/** What went wrong at a card that still waits. */
export function CardAlert({ children }: { readonly children: ReactNode }) {
  return (
    <Alert
      role="status"
      aria-live="polite"
      data-tone="danger"
      variant="destructive"
      className="bg-surface"
    >
      <AlertDescription>{children}</AlertDescription>
    </Alert>
  );
}
