package skills

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestCatalogSearchWaitsForASlowCatalog(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		service := newCatalogSearchService(
			func(ctx context.Context, _ string) ([]CatalogHit, error) {
				select {
				case <-time.After(6 * time.Second):
					return []CatalogHit{{Source: "owner/repo", Skill: "docx"}}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			},
			func(context.Context, string) ([]CatalogHit, error) {
				t.Error("the fallback ran while the catalog was still answering")
				return nil, errors.New("no box")
			},
			defaultCatalogSearchOptions(),
		)
		hits, err := service.Search(t.Context(), "docx")
		if err != nil || len(hits) != 1 {
			t.Fatalf("hits = %#v, err = %v", hits, err)
		}
	})
}

// Not parallel: it reads the process's default logger.
func TestCatalogSearchLogsWhyItFailed(t *testing.T) {
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })

	fail := func(message string) CatalogSearchFunc {
		return func(context.Context, string) ([]CatalogHit, error) {
			return nil, errors.New(message)
		}
	}
	answer := func(context.Context, string) ([]CatalogHit, error) { return []CatalogHit{}, nil }
	for _, tc := range []struct {
		name              string
		primary, fallback CatalogSearchFunc
		want              []string
	}{
		{"both fail", fail("status 429"), fail("no box"), []string{"status 429", "no box"}},
		{"the fallback answers", fail("status 429"), answer, []string{"status 429"}},
		{"the catalog answers", answer, fail("no box"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logged bytes.Buffer
			slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
			_, _ = testCatalogService(tc.primary, tc.fallback, time.Now).Search(t.Context(), "docx")
			for _, want := range tc.want {
				if !strings.Contains(logged.String(), want) {
					t.Errorf("log = %q, want %q in it", logged.String(), want)
				}
			}
			if len(tc.want) == 0 && logged.Len() != 0 {
				t.Errorf("log = %q, want nothing", logged.String())
			}
		})
	}
}
