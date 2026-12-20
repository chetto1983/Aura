package locale

import (
	"context"
	"testing"
	"time"
)

func TestResolveLangReadsAProfilesFreeText(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]Lang{
		"it": LangIT, "IT": LangIT, " Italiano ": LangIT, "it-IT": LangIT,
		"en": LangEN, "English": LangEN, "": LangEN, "fr": LangEN,
	} {
		if got := ResolveLang(raw); got != want {
			t.Errorf("ResolveLang(%q) = %q, want %q", raw, got, want)
		}
	}
}

type fixed struct{ lang Lang }

func (f fixed) Language(context.Context, string) Lang         { return f.lang }
func (fixed) Location(context.Context, string) *time.Location { return time.UTC }

func TestReportWritesEnglishWithoutALocale(t *testing.T) {
	t.Parallel()
	if got := Report(context.Background(), nil); got != LangEN {
		t.Fatalf("nil locale: %q", got)
	}
	if got := Report(context.Background(), fixed{lang: LangIT}); got != LangIT {
		t.Fatalf("Italian locale: %q", got)
	}
}
