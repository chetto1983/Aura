//go:build db_integration || crm_oracle

// Package crmtest is what the tests of the CRM's packages share: Relaticle's recorded answers with
// the rows they came from (internal/crm/testdata/relaticle), and a database made of them.
package crmtest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Recording is recorded.json: what a replay needs beside the answers.
type Recording struct {
	At      time.Time `json:"at"`
	BaseURL string    `json:"base_url"`
	Issuer  string    `json:"issuer"`
	People  []Person  `json:"people"`
}

// Person is one identity of Aura as its token names it, with the role sent beside the token.
type Person struct {
	Subject string `json:"subject"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Role    string `json:"role"`
}

// ReadRecording reads recorded.json.
func ReadRecording(t testing.TB) Recording {
	t.Helper()
	var recording Recording
	if err := json.Unmarshal(File(t, "recorded.json"), &recording); err != nil {
		t.Fatal(err)
	}
	if recording.At.IsZero() || len(recording.People) == 0 {
		t.Fatal("recorded.json names no moment or no people")
	}
	return recording
}

// File reads a file of the recording.
func File(t testing.TB, name string) []byte {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(Folder(t), name)) // #nosec G304 -- a test names its own file
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// Folder is where the recording is, from internal/crm or a package just below it.
func Folder(t testing.TB) string {
	t.Helper()
	for _, folder := range []string{"testdata/relaticle", "../testdata/relaticle"} {
		if _, err := os.Stat(folder); err == nil {
			return folder
		}
	}
	t.Fatal("internal/crm/testdata/relaticle is not where a CRM test looks for it")
	return ""
}
