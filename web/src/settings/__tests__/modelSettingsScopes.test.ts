import { describe, expect, it } from 'vitest';
import {
  ALL_SETTINGS,
  FIRST_RUN_SCOPE,
  MODELS_SCOPE,
  SERVICES_SCOPE,
  SPENDING_SCOPE,
  type SettingDef,
} from '../modelSettingsDefs';

const keys = (defs: readonly SettingDef[]) => defs.map((def) => def.key);
const sorted = (defs: readonly SettingDef[]) => keys(defs).toSorted();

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

  it('keep the first run’s fields, order and names', () => {
    expect(keys(FIRST_RUN_SCOPE)).toEqual([
      'ANTHROPIC_API_KEY',
      'AURA_LLM_MODEL',
      'AURA_LLM_BASE_URL',
      'AURA_OPENROUTER_PROVIDER_SORT',
      'AURA_OPENROUTER_SERVICES_CAP_USD',
      'AURA_OPENROUTER_MANAGEMENT_KEY',
      'AURA_IMAGE_MODEL',
      'AURA_VIDEO_MODEL',
      'AURA_LLM_PROVIDER',
    ]);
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
