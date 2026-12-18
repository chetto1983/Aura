package db

import (
	"strings"
	"testing"
)

func TestParseUUID(t *testing.T) {
	t.Parallel()

	got, err := ParseUUID("conversation_id", "00000000-0000-0000-0000-000000000001")
	if err != nil {
		t.Fatalf("ParseUUID(valid): %v", err)
	}
	if !got.Valid || got.Bytes[15] != 1 {
		t.Fatalf("ParseUUID(valid) = %+v", got)
	}

	if _, err := ParseUUID("conversation_id", "not-a-uuid"); err == nil ||
		!strings.Contains(err.Error(), `invalid conversation_id "not-a-uuid"`) {
		t.Fatalf("ParseUUID(invalid) error = %v", err)
	}
}

func TestPostgresTextSafe(t *testing.T) {
	t.Parallel()

	if got := PostgresTextSafe("plain"); got != "plain" {
		t.Fatalf("PostgresTextSafe(plain) = %q", got)
	}
	if got := PostgresTextSafe("before\x00after"); got != "before[NUL]after" {
		t.Fatalf("PostgresTextSafe(NUL) = %q", got)
	}
	// The bytes a search_files match in a binary file returned on the lab VM (2026-12-18):
	// Postgres refused the tool turn and the whole turn ended with no answer.
	if got := PostgresTextSafe("match: \xf3\x0b\x0b\x0b end"); got != "match: \uFFFD\x0b\x0b\x0b end" {
		t.Fatalf("PostgresTextSafe(invalid UTF-8) = %q", got)
	}
	if got := PostgresTextSafe("città \xff\x00"); got != "città \uFFFD[NUL]" {
		t.Fatalf("PostgresTextSafe(invalid UTF-8 and NUL) = %q", got)
	}
}

func TestOptionalTextMapsEmptyToNull(t *testing.T) {
	t.Parallel()
	if got := OptionalText(""); got.Valid {
		t.Fatalf("OptionalText(\"\") = %#v, want NULL", got)
	}
	if got := OptionalText("x"); !got.Valid || got.String != "x" {
		t.Fatalf("OptionalText(\"x\") = %#v, want a valid \"x\"", got)
	}
}
