import { describe, expect, it } from 'vitest';
import {
  ALL_SETTINGS,
  FIRST_RUN_SCOPE,
  MODEL_SETTINGS_GROUPS,
  MODELS_SCOPE,
  SERVICES_SCOPE,
  SPENDING_ONLY_KEYS,
  SPENDING_SCOPE,
  type SettingDef,
} from '../modelSettingsDefs';

const keys = (defs: readonly SettingDef[]) => defs.map((def) => def.key);
const sorted = (defs: readonly SettingDef[]) => keys(defs).toSorted();

/** What a settings' pane of ModelSettingsPanel writes. */
function pane(id: 'routing' | 'backends', omit: ReadonlySet<string> = new Set()) {
  const group = MODEL_SETTINGS_GROUPS.find((candidate) => candidate.id === id);
  if (group === undefined) throw new Error(`no group ${id}`);
  return [...group.fields, ...group.tracked].filter((def) => !omit.has(def.key));
}

describe('the scopes of the settings pages', () => {
  it('hold every key once between the three pages', () => {
    const pages = [...SPENDING_SCOPE, ...MODELS_SCOPE, ...SERVICES_SCOPE];
    expect(sorted(pages)).toEqual(sorted(ALL_SETTINGS));
    expect(new Set(keys(pages)).size).toBe(pages.length);
    expect(ALL_SETTINGS).toHaveLength(25);
  });

  it('write the services cap before the management key, then the eight limits', () => {
    expect(keys(SPENDING_SCOPE)).toEqual([
      'AURA_OPENROUTER_SERVICES_CAP_USD',
      'AURA_OPENROUTER_MANAGEMENT_KEY',
      'AURA_LLM_MAX_TOKENS',
      'AURA_MODEL_CONTEXT_WINDOW',
      'AURA_MODEL_MAX_OUTPUT_TOKENS',
      'AURA_CONTEXT_COMPACTION_TRIGGER_PERCENT',
      'AURA_LOOP_MAX_STEPS',
      'AURA_LOOP_MAX_WALLCLOCK_SEC',
      'AURA_LOOP_BACKGROUND_AFTER_SEC',
      'AURA_LOOP_BACKGROUND_MAX_SEC',
    ]);
  });

  // The other two pages are still the old panes.
  it('leave every key editable on exactly one page, the old panes included', () => {
    const shown = [...SPENDING_SCOPE, ...pane('routing', SPENDING_ONLY_KEYS), ...pane('backends')];
    expect(sorted(shown)).toEqual(sorted(ALL_SETTINGS));
  });

  it('keep the first run’s fields, order and names', () => {
    expect(keys(FIRST_RUN_SCOPE)).toEqual(keys(pane('routing')));
    expect(FIRST_RUN_SCOPE.map((def) => def.labelKey)).toEqual([
      'settings.claude.apiKey',
      'settings.fields.primaryModel',
      'settings.fields.primaryBaseUrl',
      'settings.fields.openRouterProviderSort',
      'settings.fields.openRouterServicesCap',
      'settings.fields.openRouterManagementKey',
      'settings.fields.imageModel',
      'settings.fields.videoModel',
      'settings.fields.primaryProvider',
    ]);
  });
});
