// Package sidecardb lists the databases Aura's Postgres holds for its sidecars, so that the migrate
// step creates them and the nightly backup dumps them from one place.
package sidecardb

import "os"

// Database is one sidecar's: a database, and the login role of the same name that owns it.
type Database struct {
	Name         string
	PasswordEnv  string // unset or empty: this installation does not have the sidecar
	BackupPrefix string // what its dump files are named after
}

// All returns the sidecars' databases. aura_crm is the team CRM's (docker/aura-crm).
func All() []Database {
	// G101: PasswordEnv names the variable that holds the password; no password is here.
	return []Database{{Name: "aura_crm", PasswordEnv: "AURA_CRM_DB_PASSWORD", BackupPrefix: "aura_crm"}} //nolint:gosec
}

// Password is the role's password as the environment holds it, untrimmed.
func (d Database) Password() string { return os.Getenv(d.PasswordEnv) }
