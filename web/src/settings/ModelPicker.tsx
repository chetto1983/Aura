import { useState } from 'react';
import { RefreshCw } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Spinner } from '../components/Spinner';
import type { ModelCatalogState } from './useModelCatalog';
import {
  ModelSelectorContent,
  ModelSelectorEmpty,
  ModelSelectorGroup,
  ModelSelectorItem,
  ModelSelectorList,
  ModelSelectorRoot,
  ModelSelectorSearch,
  ModelSelectorTrigger,
  ModelSelectorValue,
  type ModelOption,
} from '@/components/model-selector';
import { CommandItem } from '@/components/ui/command';
import { cn } from '@/lib/utils';

// ModelPicker is assistant-ui's model-selector element over a catalogue the daemon lists:
// the LLM endpoint's models, or OpenRouter's image or video models. The list is grouped by
// vendor (OpenRouter ids are `vendor/name`; llama.cpp and Ollama publish flat ids and land
// in one group), and `formatRow` writes the numbers a choice turns on — context window and
// token rates for an LLM, per-image or per-second prices and capabilities for media.
//
// Free text survives: llama.cpp serves aliases its catalogue does not list and an
// unreachable endpoint must not block a save, so a typed id that matches nothing is
// offered as its own row instead of being swallowed.

interface ModelPickerProps<M extends { readonly id: string }> {
  readonly id: string;
  readonly value: string;
  readonly catalog: ModelCatalogState<M>;
  readonly onChange: (value: string) => void;
  readonly formatRow: (model: M, freeLabel: string) => string;
  readonly allowCustom?: boolean;
  readonly disabled?: boolean;
  readonly noPriceLabel?: string;
  /** A row of a settings page: everyday words, its text size, and targets a thumb high. */
  readonly plain?: boolean;
  readonly emptyOption?: {
    readonly label: string;
    readonly description?: string;
  };
}

const EMPTY_MODEL_VALUE = '__aura_empty_model__';

interface ModelGroup {
  readonly name: string;
  readonly models: readonly ModelOption[];
}

// OpenRouter ids are `vendor/name`; anything without a slash is served by the endpoint
// itself and needs no vendor header.
function vendorOf(id: string): string {
  const [vendor, rest] = id.split('/');
  return rest === undefined || vendor === undefined ? '' : vendor;
}

function toModelOptions<M extends { readonly id: string }>(
  models: readonly M[],
  freeLabel: string,
  formatRow: (model: M, freeLabel: string) => string,
): readonly ModelOption[] {
  return models.map((model) => {
    const vendor = vendorOf(model.id);
    return {
      id: model.id,
      name:
        'display_name' in model &&
        typeof model.display_name === 'string' &&
        model.display_name.trim() !== ''
          ? model.display_name
          : model.id,
      description: formatRow(model, freeLabel),
      ...(vendor === '' ? {} : { keywords: [vendor] }),
    };
  });
}

function groupByVendor(options: readonly ModelOption[]): readonly ModelGroup[] {
  const groups = new Map<string, ModelOption[]>();
  for (const option of options) {
    const vendor = vendorOf(option.id);
    const bucket = groups.get(vendor);
    if (bucket === undefined) groups.set(vendor, [option]);
    else bucket.push(option);
  }
  return [...groups].map(([name, models]) => ({ name, models }));
}

export function ModelPicker<M extends { readonly id: string }>({
  id,
  value,
  catalog,
  onChange,
  formatRow,
  emptyOption,
  allowCustom = true,
  disabled = false,
  noPriceLabel,
  plain = false,
}: ModelPickerProps<M>) {
  const { t } = useTranslation();
  const [query, setQuery] = useState('');
  const words = plain ? 'settings.modelsPage.picker' : 'settings.models';
  // A field is 16px on a touch screen; the sheet that gives buttons their font beats a utility
  // unless it is marked important.
  const face = plain
    ? 'min-h-[44px] pointer-coarse:text-[length:max(1rem,16px)]!'
    : 'font-mono text-[13px]';
  const publishedOptions = toModelOptions(
    catalog.models,
    noPriceLabel ?? t(`${words}.noCharge`),
    formatRow,
  );
  const options: readonly ModelOption[] =
    emptyOption === undefined
      ? publishedOptions
      : [
          {
            id: EMPTY_MODEL_VALUE,
            name: emptyOption.label,
            ...(emptyOption.description === undefined
              ? {}
              : { description: emptyOption.description }),
          },
          ...publishedOptions,
        ];
  const pickerValue = emptyOption !== undefined && value.trim() === '' ? EMPTY_MODEL_VALUE : value;
  // The saved model may not be in the catalogue (an alias, or a route the endpoint no
  // longer serves). It still has to render as the current value rather than disappear.
  const known = options.some((option) => option.id === value);
  // "not published" is a claim about the endpoint, and it is only true once the endpoint
  // has answered: while the probe is in flight the catalogue is empty for every model,
  // and saying so about the one that is actually running would be a lie on every load.
  const unpublished = catalog.status === 'ready' ? t(`${words}.notPublished`) : '';
  const selectable =
    known || value.trim() === ''
      ? options
      : [
          {
            id: value,
            name: value,
            disabled: !allowCustom,
            ...(unpublished === '' ? {} : { description: unpublished }),
          },
          ...options,
        ];
  const typed = query.trim();
  const custom = allowCustom && typed !== '' && !selectable.some((option) => option.id === typed);

  return (
    <div className="flex flex-col gap-1.5">
      <ModelSelectorRoot
        models={selectable}
        value={pickerValue}
        onValueChange={(next) => {
          onChange(next === EMPTY_MODEL_VALUE ? '' : next);
        }}
      >
        <ModelSelectorTrigger id={id} disabled={disabled} className={cn('w-full', face)}>
          <ModelSelectorValue placeholder={t('settings.models.select')} />
        </ModelSelectorTrigger>
        <ModelSelectorContent searchable className="w-(--radix-popover-trigger-width)">
          <ModelSelectorSearch
            placeholder={t('settings.models.search')}
            value={query}
            onValueChange={setQuery}
          />
          <ModelSelectorList>
            <ModelSelectorEmpty>{t('settings.models.empty')}</ModelSelectorEmpty>
            {custom ? (
              <ModelSelectorGroup>
                <CommandItem
                  forceMount
                  value={typed}
                  onSelect={() => {
                    onChange(typed);
                  }}
                  className={face}
                >
                  {t('settings.models.useTyped', { model: typed })}
                </CommandItem>
              </ModelSelectorGroup>
            ) : null}
            {groupByVendor(selectable).map((group) => (
              <ModelSelectorGroup
                key={group.name}
                heading={group.name === '' ? undefined : group.name}
              >
                {group.models.map((model) => (
                  <ModelSelectorItem key={model.id} model={model} className={face} />
                ))}
              </ModelSelectorGroup>
            ))}
          </ModelSelectorList>
        </ModelSelectorContent>
      </ModelSelectorRoot>

      <div
        className={cn(
          'flex items-center justify-between gap-2',
          plain ? 'text-[0.9rem]' : 'text-[12px]',
        )}
      >
        <span className={catalog.error === undefined ? 'text-text-faint' : 'text-warning'}>
          {catalog.status === 'loading'
            ? t(`${words}.loading`)
            : catalog.error !== undefined
              ? t(allowCustom ? `${words}.error` : 'settings.models.accountError', {
                  message: catalog.error,
                })
              : t(`${words}.count`, { count: catalog.models.length })}
        </span>
        <button
          type="button"
          onClick={catalog.reload}
          disabled={disabled || catalog.status === 'loading'}
          className={cn(
            'inline-flex shrink-0 items-center gap-1 text-text-muted underline-offset-2 hover:underline disabled:opacity-60',
            plain && 'min-h-[44px] justify-end px-2',
          )}
        >
          {catalog.status === 'loading' ? (
            <Spinner />
          ) : (
            <RefreshCw aria-hidden="true" className="size-3" />
          )}
          {t('settings.models.refresh')}
        </button>
      </div>
    </div>
  );
}
