package main

import (
	"encoding/base64"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/mcpresource"
)

const password = "p@ss/w:rd?#"

// appKey is 32 letters A, as nobody's installation has.
var appKey = "base64:" + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("A", 32)))

func setEnv(t *testing.T, changes map[string]string) {
	t.Helper()
	env := map[string]string{
		"AURA_CRM_DB_URL": "postgres://aura_crm@127.0.0.1:1/aura_crm?sslmode=disable", "AURA_CRM_DB_PASSWORD": password,
		"AURA_CRM_ISSUER": "http://127.0.0.1:9080", "AURA_CRM_JWKS_URL": "http://aura:9080/oauth/jwks",
		"AURA_CRM_AUDIENCES": "http://aura-crm:8080/mcp, http://127.0.0.1:8098/mcp/,", "AURA_CRM_BASE_URL": "http://aura-crm:8080/",
		"AURA_CRM_LISTEN": "", "AURA_CRM_TIMEZONE": "", "AURA_CRM_COPIED": "",
		"AURA_CRM_APP_KEY": appKey, "AWS_ENDPOINT": "http://garage:3900", "AWS_BUCKET": "aura-crm", "AWS_ACCESS_KEY_ID": "GKtest",
		"AWS_SECRET_ACCESS_KEY": password, "AWS_DEFAULT_REGION": "",
	}
	maps.Copy(env, changes)
	for name, value := range env {
		t.Setenv(name, value)
	}
}

func TestConfigFromEnv(t *testing.T) {
	setEnv(t, nil)
	cfg, err := configFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.databaseURL != "postgres://aura_crm:p%40ss%2Fw%3Ard%3F%23@127.0.0.1:1/aura_crm?sslmode=disable" {
		t.Errorf("database = %q", cfg.databaseURL)
	}
	if cfg.baseURL != "http://aura-crm:8080" || cfg.listen != "0.0.0.0:8080" || cfg.timezone != "UTC" {
		t.Errorf("config = %+v", cfg)
	}
	resource := cfg.resource
	if want := []string{"http://aura-crm:8080/mcp", "http://aura-crm:8080/mcp/", "http://127.0.0.1:8098/mcp", "http://127.0.0.1:8098/mcp/"}; !slices.Equal(resource.Audiences, want) || resource.Resource != want[0] {
		t.Errorf("audiences = %q, advertised %q", resource.Audiences, resource.Resource)
	}
	if want := (mcpresource.Issuer{Name: "http://127.0.0.1:9080", JWKSURL: "http://aura:9080/oauth/jwks"}); !slices.Equal(resource.Issuers, []mcpresource.Issuer{want}) {
		t.Errorf("issuers = %+v", resource.Issuers)
	}
	if resource.Scope != "mcp:tools" || !slices.Equal(resource.RequiredClaims, []string{"email", "name"}) {
		t.Errorf("scope %q, claims %q", resource.Scope, resource.RequiredClaims)
	}

	setEnv(t, map[string]string{"AURA_CRM_LISTEN": "127.0.0.1:9", "AURA_CRM_TIMEZONE": "Europe/Rome"})
	if cfg, err := configFromEnv(); err != nil || cfg.listen != "127.0.0.1:9" || cfg.timezone != "Europe/Rome" {
		t.Errorf("config = %+v, %v", cfg, err)
	}
}

func TestConfigNamesWhatIsWrong(t *testing.T) {
	for name, test := range map[string]struct {
		changes map[string]string
		want    []string
	}{
		"nothing set": {map[string]string{"AURA_CRM_DB_URL": "", "AURA_CRM_DB_PASSWORD": " ", "AURA_CRM_ISSUER": "", "AURA_CRM_JWKS_URL": "", "AURA_CRM_AUDIENCES": "", "AURA_CRM_BASE_URL": ""},
			[]string{"AURA_CRM_DB_URL", "AURA_CRM_DB_PASSWORD", "AURA_CRM_ISSUER", "AURA_CRM_JWKS_URL", "AURA_CRM_AUDIENCES", "AURA_CRM_BASE_URL"}},
		"no address among the commas": {map[string]string{"AURA_CRM_AUDIENCES": " , /"}, []string{"AURA_CRM_AUDIENCES"}},
		"a zone nobody knows":         {map[string]string{"AURA_CRM_TIMEZONE": "Europe/Roma"}, []string{"AURA_CRM_TIMEZONE", "Europe/Roma"}},
		"the machine's own zone":      {map[string]string{"AURA_CRM_TIMEZONE": "Local"}, []string{"AURA_CRM_TIMEZONE"}},
		"an address without a role":   {map[string]string{"AURA_CRM_DB_URL": "postgres://127.0.0.1/aura_crm"}, []string{"AURA_CRM_DB_URL"}},
		"an address without a name":   {map[string]string{"AURA_CRM_DB_URL": "postgres://aura_crm@127.0.0.1/"}, []string{"AURA_CRM_DB_URL"}},
		"not an address":              {map[string]string{"AURA_CRM_DB_URL": "postgres://aura_crm:hidden%zz@h/x"}, []string{"AURA_CRM_DB_URL"}},
	} {
		t.Run(name, func(t *testing.T) {
			setEnv(t, test.changes)
			_, err := configFromEnv()
			if err == nil {
				t.Fatal("accepted")
			}
			for _, want := range test.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q, want %q in it", err, want)
				}
			}
			if strings.Contains(err.Error(), password) || strings.Contains(err.Error(), "hidden") {
				t.Errorf("the error shows the password: %v", err)
			}
		})
	}
}

// Any variable of the files that is missing leaves the CRM without files, and the log says which. A key that is
// not one stops it: nothing would open, and nobody would know why.
func TestConfigOfTheFiles(t *testing.T) {
	setEnv(t, nil)
	cfg, err := configFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.files; got.signer == nil || got.bucket != "aura-crm" || got.store.Endpoint != "http://garage:3900" || got.store.Region != "garage" || !got.store.PathStyle || len(got.missing) != 0 {
		t.Errorf("files at %q in %q, missing %q", got.store.Endpoint, got.bucket, got.missing)
	}
	if files, err := openFiles(t.Context(), cfg.files, slog.New(slog.DiscardHandler)); err != nil || files == nil {
		t.Errorf("the files are %v, %v", files, err)
	}
	for _, name := range []string{"AURA_CRM_APP_KEY", "AWS_ENDPOINT", "AWS_BUCKET", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"} {
		setEnv(t, map[string]string{name: " "})
		cfg, err := configFromEnv()
		if err != nil || !slices.Equal(cfg.files.missing, []string{name}) {
			t.Fatalf("without %s: missing %q, %v", name, cfg.files.missing, err)
		}
		var logged strings.Builder
		files, err := openFiles(t.Context(), cfg.files, slog.New(slog.NewTextHandler(&logged, nil)))
		if said := logged.String(); err != nil || files != nil || !strings.Contains(said, name) || strings.Contains(said, password) || strings.Contains(said, appKey) {
			t.Errorf("without %s: %v, %v, logs %s", name, files, err, said)
		}
	}
	for _, key := range []string{strings.TrimPrefix(appKey, "base64:"), "base64:QUFB", "base64:not a key", appKey + "QUFB"} {
		setEnv(t, map[string]string{"AURA_CRM_APP_KEY": key})
		if _, err := configFromEnv(); err == nil || !strings.Contains(err.Error(), "AURA_CRM_APP_KEY") || strings.Contains(err.Error(), "QUFB") {
			t.Errorf("a key that is not one = %v", err)
		}
	}
}

func TestRunStopsWhereItCannotGoOn(t *testing.T) {
	setEnv(t, map[string]string{"AURA_CRM_ISSUER": ""})
	if err := run(t.Context(), slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "AURA_CRM_ISSUER") {
		t.Errorf("run without an issuer = %v", err)
	}
	setEnv(t, nil)
	if err := run(t.Context(), slog.New(slog.DiscardHandler)); err == nil || strings.Contains(err.Error(), password) || !strings.Contains(err.Error(), "database") {
		t.Errorf("run without a database = %v", err)
	}
}
