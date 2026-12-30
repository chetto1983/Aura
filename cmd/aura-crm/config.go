package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
	_ "time/tzdata" // the image has no zone files

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmserver"
	"github.com/chetto1983/aura/internal/mcpresource"
	"github.com/chetto1983/aura/internal/objectstore"
)

const (
	tokenScope    = "mcp:tools"
	defaultListen = "0.0.0.0:8080"
)

type config struct {
	databaseURL, baseURL, listen, timezone string
	// copied is somebody's word that the database was copied: the first start drops tables for good.
	copied   bool
	resource mcpresource.Config
	files    filesConfig
}

// filesConfig is where the files of the CRM are and what their links are signed with. The
// bucket's variables have the names compose.yaml already gives this container.
type filesConfig struct {
	signer *crm.Signer
	bucket string
	store  objectstore.S3Config
	// missing are the variables that are not set. With any, the CRM works and keeps no files.
	missing []string
}

// configFromEnv reads the environment, and names everything wrong with it at once.
func configFromEnv() (config, error) {
	var wrong []error
	required := func(name string) string {
		value := strings.TrimSpace(os.Getenv(name))
		if value == "" {
			wrong = append(wrong, errors.New(name+" is not set"))
		}
		return value
	}
	address, password := required("AURA_CRM_DB_URL"), required("AURA_CRM_DB_PASSWORD")
	issuer, keys := required("AURA_CRM_ISSUER"), required("AURA_CRM_JWKS_URL")
	audiences := splitAudiences(required("AURA_CRM_AUDIENCES"))
	cfg := config{
		baseURL:  strings.TrimRight(required("AURA_CRM_BASE_URL"), "/"),
		listen:   optional("AURA_CRM_LISTEN", defaultListen),
		timezone: optional("AURA_CRM_TIMEZONE", "UTC"),
		copied:   optional("AURA_CRM_COPIED", "") == "1",
	}
	if len(wrong) > 0 {
		return config{}, errors.Join(wrong...)
	}
	if len(audiences) == 0 {
		wrong = append(wrong, errors.New("AURA_CRM_AUDIENCES names no address"))
	}
	var err error
	if cfg.databaseURL, err = withPassword(address, password); err != nil {
		wrong = append(wrong, err)
	}
	if cfg.files, err = filesFromEnv(); err != nil {
		wrong = append(wrong, err)
	}
	// "Local" is the machine's zone to Go and nothing to Postgres.
	if _, err := time.LoadLocation(cfg.timezone); err != nil || cfg.timezone == "Local" {
		wrong = append(wrong, fmt.Errorf("AURA_CRM_TIMEZONE is %q, want a name such as Europe/Rome", cfg.timezone))
	}
	if len(wrong) > 0 {
		return config{}, errors.Join(wrong...)
	}
	cfg.resource = mcpresource.Config{
		Issuers:  []mcpresource.Issuer{mcpresource.NewIssuer(issuer, keys)},
		Resource: audiences[0], Audiences: audiences,
		Scope: tokenScope, RequiredClaims: crmserver.RequiredClaims,
	}
	return cfg, nil
}

func filesFromEnv() (filesConfig, error) {
	var files filesConfig
	needed := func(name string) string {
		value := strings.TrimSpace(os.Getenv(name))
		if value == "" {
			files.missing = append(files.missing, name)
		}
		return value
	}
	key := needed("AURA_CRM_APP_KEY")
	files.bucket = needed("AWS_BUCKET")
	files.store = objectstore.S3Config{
		Endpoint: needed("AWS_ENDPOINT"), AccessKey: needed("AWS_ACCESS_KEY_ID"), SecretKey: needed("AWS_SECRET_ACCESS_KEY"),
		Region: optional("AWS_DEFAULT_REGION", "garage"), PathStyle: true,
	}
	if len(files.missing) > 0 {
		return files, nil
	}
	var err error
	if files.signer, err = crm.NewSigner(key); err != nil {
		return files, fmt.Errorf("AURA_CRM_APP_KEY: %w", err)
	}
	return files, nil
}

func optional(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

// withPassword is the database's address with the password in it. Its errors show neither.
func withPassword(address, password string) (string, error) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || parsed.User.Username() == "" || strings.Trim(parsed.Path, "/") == "" {
		return "", errors.New("AURA_CRM_DB_URL is not postgres://role@host:port/database")
	}
	parsed.User = url.UserPassword(parsed.User.Username(), password)
	return parsed.String(), nil
}

// splitAudiences reads the addresses the service answers at, the first being the one it advertises.
// Each is accepted with and without a final slash, because what a token carries is the address as
// its client typed it.
func splitAudiences(raw string) []string {
	var audiences []string
	for entry := range strings.SplitSeq(raw, ",") {
		if entry = strings.TrimRight(strings.TrimSpace(entry), "/"); entry != "" {
			audiences = append(audiences, entry, entry+"/")
		}
	}
	return audiences
}
