package db

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const postgresTextNULReplacement = "[NUL]"

// ParseUUID validates a caller-supplied UUID at the Postgres boundary.
func ParseUUID(field, value string) (pgtype.UUID, error) {
	parsed, err := uuid.Parse(value)
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("invalid %s %q: %w", field, value, err)
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}, nil
}

// OptionalText maps the empty string to SQL NULL, for an optional text column where "" and
// NULL mean the same absence. Five stores each carried their own copy of it.
func OptionalText(value string) pgtype.Text {
	return pgtype.Text{String: value, Valid: value != ""}
}

// PostgresTextSafe replaces what PostgreSQL text cannot store: NUL, and bytes that are not
// UTF-8 (SQLSTATE 22021), which a tool reading a binary file returns.
func PostgresTextSafe(value string) string {
	value = strings.ToValidUTF8(value, "\uFFFD")
	if !strings.ContainsRune(value, '\x00') {
		return value
	}
	return strings.ReplaceAll(value, "\x00", postgresTextNULReplacement)
}
