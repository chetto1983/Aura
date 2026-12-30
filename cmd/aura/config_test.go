package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/settings"
)

// withTempHome points HOME (and USERPROFILE on Windows) at a temp dir so
// ~/.aura/llm.json resolves under it, and clears OPENROUTER_API_KEY so the
// load-order chain is deterministic. It returns the resolved llm.json path.
func withTempHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows reads USERPROFILE
	t.Setenv("OPENROUTER_API_KEY", "")
	// Neutralize any AURA_LLM_* overrides leaking from the dev environment.
	for _, k := range []string{"AURA_LLM_MODEL", "AURA_LLM_BASE_URL", "AURA_LLM_TEMPERATURE", "AURA_LLM_MAX_TOKENS", "AURA_LLM_ADAPTIVE_REASONING"} {
		t.Setenv(k, "")
	}
	return filepath.Join(home, ".aura", "llm.json")
}

// TestConfig_SetCreatesFile asserts `set` creates ~/.aura/llm.json (dir + file)
// under a temp HOME and persists the file-tier key (D-24).
func TestConfig_SetCreatesFile(t *testing.T) {
	path := withTempHome(t)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("precondition: %s should not exist yet", path)
	}

	configSet([]string{"llm.model", "openai/gpt-test"})

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read written config: %v", err)
	}
	if !strings.Contains(string(data), "openai/gpt-test") {
		t.Fatalf("written config missing the model value:\n%s", data)
	}
}

// TestConfig_SetThenGet asserts a value written by `set` is read back by `get`
// through the full load-order chain (effective config).
func TestConfig_SetThenGet(t *testing.T) {
	withTempHome(t)

	configSet([]string{"llm.model", "openai/gpt-test"})

	cfg, err := loadLLMConfigTolerant()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	got, ok := getConfigKey(cfg, "llm.model")
	if !ok {
		t.Fatal("getConfigKey llm.model: not ok")
	}
	if got != "openai/gpt-test" {
		t.Fatalf("get llm.model = %q, want openai/gpt-test", got)
	}
}

// TestConfig_SetNumericValidation asserts a bad numeric value is a clear error and
// is NOT persisted (operator typo must not be silently absorbed).
func TestConfig_SetNumericValidation(t *testing.T) {
	withTempHome(t)
	raw, err := readConfigFile("ignored")
	if err != nil {
		t.Fatalf("readConfigFile empty: %v", err)
	}
	if err := setConfigKey(raw, "llm.max_tokens", "not-a-number"); err == nil {
		t.Fatal("setConfigKey with bad int should error")
	}
	if err := setConfigKey(raw, "llm.temperature", "0.3"); err != nil {
		t.Fatalf("setConfigKey valid float: %v", err)
	}
	for _, key := range []string{"llm.max_tokens", "llm.context_window", "llm.max_output_tokens"} {
		if err := setConfigKey(raw, key, "0"); err == nil {
			t.Fatalf("setConfigKey accepted nonpositive %s", key)
		}
	}
}

func TestValidateConfigCandidateRejectsInvalidTokenCombination(t *testing.T) {
	cfg := &llm.Config{
		ContextWindow:       128_000,
		MaxTokens:           4096,
		MaxTokensConfigured: true,
		MaxOutputTokens:     32_768,
	}
	cases := []struct {
		key, value string
	}{
		{"llm.max_output_tokens", "4095"},
		{"llm.context_window", "33000"},
		{"llm.max_tokens", "32769"},
	}
	for _, tc := range cases {
		if err := validateConfigCandidate(cfg, tc.key, tc.value); err == nil {
			t.Errorf("validateConfigCandidate(%q,%q) accepted invalid token budget", tc.key, tc.value)
		}
	}
}

// TestConfig_SetThenGetAdaptiveReasoning asserts the adaptive reasoning knob is
// available through the same file-tier config surface as the rest of llm.Config.
func TestConfig_SetThenGetAdaptiveReasoning(t *testing.T) {
	withTempHome(t)

	configSet([]string{"llm.adaptive_reasoning", "false"})

	cfg, err := loadLLMConfigTolerant()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	got, ok := getConfigKey(cfg, "llm.adaptive_reasoning")
	if !ok {
		t.Fatal("getConfigKey llm.adaptive_reasoning: not ok")
	}
	if got != "false" {
		t.Fatalf("get llm.adaptive_reasoning = %q, want false", got)
	}
}

// TestConfig_SetRejectsAPIKey asserts the api_key is never settable via this file
// (D-28: it comes from .env / the environment).
func TestConfig_SetRejectsAPIKey(t *testing.T) {
	rawMap, _ := readConfigFile("ignored")
	if err := setConfigKey(rawMap, "llm.api_key", "sk-or-leak"); err == nil {
		t.Fatal("setting llm.api_key should be rejected")
	}
}

// TestConfig_ShowRedactsAPIKey asserts `show` renders the API key as REDACTED and
// the real key value NEVER appears in the output (T-03-01 release-blocking).
func TestConfig_ShowRedactsAPIKey(t *testing.T) {
	withTempHome(t)
	const realKey = "sk-or-SENTINEL-CONFIG-SHOW-DO-NOT-LEAK-998877"
	t.Setenv("OPENROUTER_API_KEY", realKey)

	out := captureStdout(t, configShow)

	if strings.Contains(out, realKey) {
		t.Fatalf("config show LEAKED the real API key:\n%s", out)
	}
	if !strings.Contains(out, redactedAPIKey) {
		t.Fatalf("config show did not render %q (api_key line):\n%s", redactedAPIKey, out)
	}
	if !strings.Contains(out, "model:") {
		t.Fatalf("config show missing the model line:\n%s", out)
	}
}

// TestConfig_ShowNoKeyBlank asserts `show` renders a blank api_key (not REDACTED)
// when no key is configured, and does not fail-fast on the empty key (D-24).
func TestConfig_ShowNoKeyBlank(t *testing.T) {
	withTempHome(t)
	out := captureStdout(t, configShow)
	if strings.Contains(out, redactedAPIKey) {
		t.Fatalf("config show should not print REDACTED when no key is set:\n%s", out)
	}
	if !strings.Contains(out, "model:") {
		t.Fatalf("config show missing the model line:\n%s", out)
	}
}

// fakeSettingsLister serves aura.settings rows without a database, so both branches of
// the overlay are exercised against the REAL settings.OverlayEnv and the real llm.Load.
type fakeSettingsLister struct{ rows []sqlc.AuraSettings }

func (f *fakeSettingsLister) List(context.Context) ([]sqlc.AuraSettings, error) {
	return f.rows, nil
}

func (f *fakeSettingsLister) Secret(_ context.Context, key string) (string, error) {
	for _, row := range f.rows {
		if row.Key == key {
			return row.Value, nil
		}
	}
	return "", nil
}

// cliSettings stands rows in for the aura.settings a CLI command reads, so no test dials the
// developer's Postgres.
func cliSettings(t *testing.T, rows ...sqlc.AuraSettings) {
	t.Helper()
	restore := settingsListerForCLI
	t.Cleanup(func() { settingsListerForCLI = restore })
	settingsListerForCLI = func(context.Context) (settings.SecretLister, func(), string) {
		return &fakeSettingsLister{rows: rows}, func() {}, ""
	}
}

// TestConfigShowResolvesTheDatabaseTier is the defect this seam closes. `aura config
// show` documented itself as printing "the effective config" while resolving only the
// built-in/.env/llm.json/AURA_LLM_* tiers -- never aura.settings, which is where a
// cockpit-configured deployment actually keeps its provider and model, and which the
// daemon applies at boot. Measured on 2026-09-09: an operator running Ollama was shown
// internal/llm/config.go's three default constants verbatim.
func TestConfigShowResolvesTheDatabaseTier(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "sk-test")
	t.Setenv("AURA_LLM_MODEL", "")
	t.Setenv("AURA_LLM_BASE_URL", "")

	cliSettings(t,
		sqlc.AuraSettings{Key: "AURA_LLM_MODEL", Value: "qwen3:8b"},
		sqlc.AuraSettings{Key: "AURA_LLM_BASE_URL", Value: "http://127.0.0.1:11434/v1"},
	)

	cfg, note, err := loadLLMConfigAndOverlayNote()
	if err != nil {
		t.Fatalf("loadLLMConfigAndOverlayNote: %v", err)
	}
	if note != "" {
		t.Errorf("note = %q, want empty when the overlay applied", note)
	}
	if cfg.Model != "qwen3:8b" {
		t.Errorf("model = %q, want the aura.settings row — the compiled-in default is what this test exists to stop being reported as effective", cfg.Model)
	}
	if cfg.BaseURL != "http://127.0.0.1:11434/v1" {
		t.Errorf("base_url = %q, want the aura.settings row", cfg.BaseURL)
	}
}

// TestCLIConfigEmbedsOnTheRouteAndKeyTheDaemonRuns: `aura docs search` embedded its query on
// the .env route while the daemon ran the cockpit's. Measured on the lab VM 2026-09-24 with
// pplx-embed applied: 43/43 passages stamped in its space, yet every CLI search answered
// lexical_only / embedding_space_mismatch, because the CLI named the local space.
func TestCLIConfigEmbedsOnTheRouteAndKeyTheDaemonRuns(t *testing.T) {
	t.Setenv("AURA_EMBED_BASE_URL", "http://aura-llama-embed:8081")
	t.Setenv("AURA_EMBED_MODEL", "")
	t.Setenv("OPENROUTER_API_KEY", "")
	cliSettings(t,
		sqlc.AuraSettings{Key: "AURA_EMBED_MODEL", Value: "perplexity/pplx-embed-v1-0.6b"},
		sqlc.AuraSettings{Key: "OPENROUTER_API_KEY", Value: "sk-sealed"},
	)
	var notes strings.Builder
	cfg := cliConfig(context.Background(), &notes)
	if cfg.Embed.CloudModel != "perplexity/pplx-embed-v1-0.6b" || cfg.LLM.APIKey != "sk-sealed" {
		t.Fatalf("embed model %q, key set %v: want the aura.settings route and its stored key",
			cfg.Embed.CloudModel, cfg.LLM.APIKey != "")
	}
	if notes.Len() != 0 {
		t.Fatalf("notes = %q, want none when the overlay applied", notes.String())
	}
}

// TestConfigShowSaysWhenItCouldNotReachTheDatabase proves the degraded path is stated
// rather than silent: reading the lower tiers is still useful, and `config show` must
// keep working before the database exists -- but it must not pass them off as effective.
func TestConfigShowSaysWhenItCouldNotReachTheDatabase(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "sk-test")

	restore := settingsListerForCLI
	t.Cleanup(func() { settingsListerForCLI = restore })
	settingsListerForCLI = func(context.Context) (settings.SecretLister, func(), string) {
		return nil, nil, "no database configured, so aura.settings was not consulted"
	}

	cfg, note, err := loadLLMConfigAndOverlayNote()
	if err != nil {
		t.Fatalf("loadLLMConfigAndOverlayNote: %v", err)
	}
	if cfg == nil {
		t.Fatal("config is nil: an unreachable database must degrade, not fail")
	}
	if !strings.Contains(note, "aura.settings was not consulted") {
		t.Errorf("note = %q, want it to say the database tier was skipped", note)
	}
}
