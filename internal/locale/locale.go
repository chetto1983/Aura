// Package locale is the language and time zone an identity's fixed text is written in.
package locale

import (
	"context"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
)

// Lang is the language of a fixed text: the identity's own, else English.
type Lang string

// The two languages the fixed texts are written in.
const (
	LangIT Lang = "it"
	LangEN Lang = "en"
)

// ResolveLang reads a profile's free-text language.
func ResolveLang(raw string) Lang {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "it") {
		return LangIT
	}
	return LangEN
}

// Locale gives an identity's language and zone, read at use.
type Locale interface {
	Language(ctx context.Context, identityID string) Lang
	Location(ctx context.Context, identityID string) *time.Location
}

// Report is the language a scheduled run writes its report in: the identity in ctx's, English
// without a Locale.
func Report(ctx context.Context, l Locale) Lang {
	if l == nil {
		return LangEN
	}
	return l.Language(ctx, identityctx.IdentityID(ctx))
}
