import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowDown, ArrowUp, Plus, Settings2, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { crmErrorText } from '../crmModel';
import {
  draftOf,
  draftProblem,
  moveDraft,
  moveTargets,
  removedStages,
  stageChange,
  type DraftStage,
} from './stageDraft';
import { fetchCRMStages, saveCRMStages, type CRMStage } from './settingsApi';
import { useCapabilities } from '@/admin/useAdmin';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';

const STAGES_KEY = ['crm', 'settings', 'stages'] as const;

/** "Impostazioni CRM", the pipeline's stages: an administrator renames, reorders, adds and removes
 * them, and says where a removed stage's deals go. Relaticle applies the whole list at once, and
 * refuses it if someone changed the stages since they were read. Nobody else sees the button:
 * Relaticle would refuse them anyway. */
export function CRMStageSettings() {
  const { t } = useTranslation();
  const { isAdmin } = useCapabilities();
  const [open, setOpen] = useState(false);
  if (!isAdmin) return null;
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true);
        }}
      >
        <Settings2 aria-hidden="true" />
        {t('crm.stages.open')}
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{t('crm.stages.title')}</DialogTitle>
            <DialogDescription>{t('crm.stages.description')}</DialogDescription>
          </DialogHeader>
          {open && (
            <StagesEditor
              onDone={() => {
                setOpen(false);
              }}
            />
          )}
        </DialogContent>
      </Dialog>
    </>
  );
}

function StagesEditor({ onDone }: { readonly onDone: () => void }) {
  const { t } = useTranslation();
  const stages = useQuery({ queryKey: STAGES_KEY, queryFn: fetchCRMStages, retry: false });
  // The draft starts from a read made for this opening, never from the cache of an earlier one:
  // a list someone changed since would only come back refused.
  if (stages.data === undefined || !stages.isFetchedAfterMount) {
    return (
      <p role={stages.isError ? 'alert' : 'status'} className="text-sm text-text-muted">
        {stages.isError ? crmErrorText(stages.error, t) : t('crm.loading')}
      </p>
    );
  }
  return <StagesForm stages={stages.data} onDone={onDone} />;
}

function StagesForm({
  stages,
  onDone,
}: {
  readonly stages: readonly CRMStage[];
  readonly onDone: () => void;
}) {
  const { t } = useTranslation();
  const client = useQueryClient();
  // The list as the dialog opened on it, which the draft edits. A refetch while it is open
  // (another administrator's change) must not reach the save: Relaticle refuses a change made on
  // a list it no longer has only if the change names the list that was read.
  const [opened] = useState(stages);
  const [draft, setDraft] = useState<DraftStage[]>(() => draftOf(opened));
  const [moves, setMoves] = useState<Record<string, string>>({});
  const [added, setAdded] = useState('');
  const [nextKey, setNextKey] = useState(0);
  const save = useMutation({
    mutationFn: () => saveCRMStages(stageChange(opened, draft, moves)),
    onSuccess: async () => {
      // The pipeline's columns and every form's stage choices come from the schema.
      await client.invalidateQueries({ queryKey: ['crm'] });
      onDone();
    },
  });
  const problem = draftProblem(opened, draft, moves);
  const deals = new Map(opened.map((stage) => [stage.id, stage.deals]));
  const removed = removedStages(opened, draft).filter((stage) => stage.deals > 0);
  const targets = moveTargets(draft).map((stage) => ({ value: stage.id ?? '', label: stage.name }));

  function rename(key: string, name: string) {
    setDraft((current) => current.map((stage) => (stage.key === key ? { ...stage, name } : stage)));
  }

  function add() {
    const name = added.trim();
    if (name === '') return;
    setDraft((current) => [...current, { key: `new-${String(nextKey)}`, name }]);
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
      <ol className="grid max-h-80 gap-1.5 overflow-y-auto">
        {draft.map((stage, index) => (
          <li key={stage.key} className="flex items-center gap-1.5">
            <Input
              value={stage.name}
              aria-label={t('crm.stages.name', { n: index + 1 })}
              className="h-8 flex-1"
              onChange={(event) => {
                rename(stage.key, event.target.value);
              }}
            />
            <span className="w-16 text-right text-xs text-text-muted tabular-nums">
              {stage.id === undefined
                ? t('crm.stages.new')
                : t('crm.stages.deals', { count: deals.get(stage.id) ?? 0 })}
            </span>
            <Button
              type="button"
              size="icon"
              variant="ghost"
              aria-label={t('crm.stages.up', { name: stage.name })}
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
              aria-label={t('crm.stages.down', { name: stage.name })}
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
              aria-label={t('crm.stages.remove', { name: stage.name })}
              onClick={() => {
                setDraft((current) => current.filter((item) => item.key !== stage.key));
              }}
            >
              <Trash2 aria-hidden="true" />
            </Button>
          </li>
        ))}
      </ol>
      <div className="flex gap-1.5">
        <Input
          value={added}
          aria-label={t('crm.stages.addName')}
          placeholder={t('crm.stages.addName')}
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
          {t('crm.stages.add')}
        </Button>
      </div>
      {removed.map((stage) => (
        <div key={stage.id} className="grid gap-1 text-sm">
          <span>{t('crm.stages.moveFrom', { name: stage.name, count: stage.deals })}</span>
          <Select
            size="sm"
            aria-label={t('crm.stages.moveTo', { name: stage.name })}
            placeholder={t('crm.stages.choose')}
            value={moves[stage.id] ?? ''}
            options={targets}
            onValueChange={(value) => {
              setMoves((current) => ({ ...current, [stage.id]: value }));
            }}
          />
        </div>
      ))}
      {problem !== null && problem !== 'unchanged' && (
        <p role="status" className="text-sm text-text-muted">
          {t(`crm.stages.problem.${problem}`)}
        </p>
      )}
      {save.isError && (
        <p role="alert" className="text-sm text-danger">
          {crmErrorText(save.error, t)}
        </p>
      )}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          {t('crm.stages.cancel')}
        </Button>
        <Button type="submit" disabled={problem !== null || save.isPending}>
          {save.isPending ? t('crm.stages.saving') : t('crm.stages.save')}
        </Button>
      </DialogFooter>
    </form>
  );
}
