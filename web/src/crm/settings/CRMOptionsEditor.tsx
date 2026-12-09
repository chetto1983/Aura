import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { crmErrorText } from '../crmModel';
import {
  draftOf,
  draftProblem,
  moveDraft,
  moveTargets,
  optionChange,
  removedOptions,
  type DraftOption,
} from './optionDraft';
import { CRMOptionColor } from './CRMOptionColor';
import type { CRMOptions, CRMOptionsSource } from './settingsApi';
import { Button } from '@/components/ui/button';
import { DialogFooter } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';

/** The words an editor speaks: the stages' (deals) or a choice field's (records). */
export type CRMOptionsWords = 'crm.stages' | 'crm.choices';

interface EditorProps {
  readonly source: CRMOptionsSource;
  readonly words: CRMOptionsWords;
  readonly onDone: () => void;
}

/** A choice field's options, the pipeline's stages among them: an administrator renames,
 * reorders, adds, recolours where the field shows colours, and removes them, and says where a
 * removed option's records go. Relaticle applies
 * the whole list at once, and refuses it if someone changed the options since they were read. */
export function CRMOptionsEditor({ source, words, onDone }: EditorProps) {
  const { t } = useTranslation();
  const options = useQuery({ queryKey: source.key, queryFn: source.fetch, retry: false });
  // The draft starts from a read made for this opening, never from the cache of an earlier one:
  // a list someone changed since would only come back refused.
  if (options.data === undefined || !options.isFetchedAfterMount) {
    return (
      <p role={options.isError ? 'alert' : 'status'} className="text-sm text-text-muted">
        {options.isError ? crmErrorText(options.error, t) : t('crm.loading')}
      </p>
    );
  }
  return <OptionsForm read={options.data} source={source} words={words} onDone={onDone} />;
}

function OptionsForm({ read, source, words, onDone }: EditorProps & { readonly read: CRMOptions }) {
  const { t } = useTranslation();
  const client = useQueryClient();
  // The list as the dialog opened on it, which the draft edits. A refetch while it is open
  // (another administrator's change) must not reach the save: Relaticle refuses a change made on
  // a list it no longer has only if the change names the list that was read.
  const [{ colors, encrypted, options: opened }] = useState(read);
  const [draft, setDraft] = useState<DraftOption[]>(() => draftOf(opened));
  const [moves, setMoves] = useState<Record<string, string>>({});
  const [added, setAdded] = useState('');
  const [nextKey, setNextKey] = useState(0);
  const save = useMutation({
    mutationFn: () => source.save(optionChange(opened, draft, moves)),
    onSuccess: async () => {
      // The pipeline's columns and every form's choices come from the schema.
      await client.invalidateQueries({ queryKey: ['crm'] });
      onDone();
    },
  });
  const problem = draftProblem(opened, draft, moves);
  const records = new Map(opened.map((option) => [option.id, option.records]));
  const removed = removedOptions(opened, draft).filter((option) => option.records > 0);
  const targets = moveTargets(draft).map((option) => ({
    value: option.id ?? '',
    label: option.name,
  }));

  function change(key: string, what: Partial<Pick<DraftOption, 'name' | 'color' | 'description'>>) {
    setDraft((current) =>
      current.map((option) => (option.key === key ? { ...option, ...what } : option)),
    );
  }

  function add() {
    const name = added.trim();
    if (name === '') return;
    setDraft((current) => [
      ...current,
      { key: `new-${String(nextKey)}`, name, color: null, description: '' },
    ]);
    setNextKey((key) => key + 1);
    setAdded('');
  }

  return (
    <form
      className="grid gap-3"
      onSubmit={(event) => {
        event.preventDefault();
        if (problem === null) save.mutate();
      }}
    >
      {/* The dialog scrolls, not the list: a list scrolling inside it stopped mid-row with no
          cue. A row wraps its controls under the name when the name would get less than 15rem,
          so a long stage name is read whole on a phone (UI audit 2026-12-08, H1). */}
      <ol className="grid gap-x-1.5 gap-y-2.5">
        {draft.map((option, index) => (
          <li key={option.key} className="flex flex-wrap items-center gap-x-1.5 gap-y-1">
            <div className="flex min-w-0 flex-1 basis-60 items-center gap-1.5">
              {colors && (
                <CRMOptionColor
                  value={option.color}
                  label={t(`${words}.color`, { name: option.name })}
                  onChange={(color) => {
                    change(option.key, { color });
                  }}
                />
              )}
              <Input
                value={option.name}
                aria-label={t(`${words}.name`, { n: index + 1 })}
                className="h-8 min-w-0 flex-1"
                onChange={(event) => {
                  change(option.key, { name: event.target.value });
                }}
              />
            </div>
            <div className="ml-auto flex items-center gap-1.5">
              <span className="min-w-16 whitespace-nowrap text-right text-xs text-text-muted tabular-nums">
                {option.id === undefined
                  ? t(`${words}.new`)
                  : t(`${words}.records`, { count: records.get(option.id) ?? 0 })}
              </span>
              <Button
                type="button"
                size="icon"
                variant="ghost"
                aria-label={t(`${words}.up`, { name: option.name })}
                disabled={index === 0}
                onClick={() => {
                  setDraft((current) => moveDraft(current, index, index - 1));
                }}
              >
                <ArrowUp aria-hidden="true" />
              </Button>
              <Button
                type="button"
                size="icon"
                variant="ghost"
                aria-label={t(`${words}.down`, { name: option.name })}
                disabled={index === draft.length - 1}
                onClick={() => {
                  setDraft((current) => moveDraft(current, index, index + 1));
                }}
              >
                <ArrowDown aria-hidden="true" />
              </Button>
              <Button
                type="button"
                size="icon"
                variant="ghost"
                aria-label={t(`${words}.remove`, { name: option.name })}
                onClick={() => {
                  setDraft((current) => current.filter((item) => item.key !== option.key));
                }}
              >
                <Trash2 aria-hidden="true" />
              </Button>
            </div>
            {/* One row that grows with the text (field-sizing-content); Relaticle keeps 500. */}
            {!encrypted && (
              <Textarea
                value={option.description}
                rows={1}
                maxLength={500}
                aria-label={t(`${words}.describe`, { name: option.name })}
                placeholder={t(`${words}.describeHint`)}
                className="min-h-8 basis-full py-1.5 text-sm"
                onChange={(event) => {
                  change(option.key, { description: event.target.value });
                }}
              />
            )}
          </li>
        ))}
      </ol>
      <div className="flex gap-1.5">
        <Input
          value={added}
          aria-label={t(`${words}.addName`)}
          placeholder={t(`${words}.addName`)}
          className="h-8 flex-1"
          onChange={(event) => {
            setAdded(event.target.value);
          }}
          onKeyDown={(event) => {
            if (event.key === 'Enter') {
              event.preventDefault();
              add();
            }
          }}
        />
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={added.trim() === ''}
          onClick={add}
        >
          <Plus aria-hidden="true" />
          {t(`${words}.add`)}
        </Button>
      </div>
      {removed.map((option) => (
        <div key={option.id} className="grid gap-1 text-sm">
          <span>{t(`${words}.moveFrom`, { name: option.name, count: option.records })}</span>
          <Select
            size="sm"
            aria-label={t(`${words}.moveTo`, { name: option.name })}
            placeholder={t(`${words}.choose`)}
            value={moves[option.id] ?? ''}
            options={targets}
            onValueChange={(value) => {
              setMoves((current) => ({ ...current, [option.id]: value }));
            }}
          />
        </div>
      ))}
      {problem !== null && problem !== 'unchanged' && (
        <p role="status" className="text-sm text-text-muted">
          {t(`${words}.problem.${problem}`)}
        </p>
      )}
      {save.isError && (
        <p role="alert" className="text-sm text-danger">
          {crmErrorText(save.error, t)}
        </p>
      )}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          {t(`${words}.cancel`)}
        </Button>
        <Button type="submit" disabled={problem !== null || save.isPending}>
          {save.isPending ? t(`${words}.saving`) : t(`${words}.save`)}
        </Button>
      </DialogFooter>
    </form>
  );
}
