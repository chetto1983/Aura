package manager

import (
	"testing"

	"github.com/chetto1983/aura/internal/mcp"
)

func TestCatalogWordsAreComplete(t *testing.T) {
	entries := BuiltInCatalog()
	if len(entries) != len(catalogWords) {
		t.Errorf("%d entries and %d sets of words", len(entries), len(catalogWords))
	}
	for _, e := range entries {
		for field, v := range map[string]string{
			"title.it": e.Title.IT, "title.en": e.Title.EN,
			"about.it": e.About.IT, "about.en": e.About.EN, "icon": e.Icon,
		} {
			if v == "" {
				t.Errorf("%s has no %s", e.Name, field)
			}
		}
	}
}

// The words belong to the recipe, so they follow its source and not the name it is installed under.
func TestCatalogWordsFollowTheSource(t *testing.T) {
	for source, title := range map[string]string{
		mcp.SourceRecipeMail:               "Posta, calendario e contatti",
		mcp.BrowserRecipeSource:            "Browser",
		mcp.CraftRecipeSource("gridcraft"): "Fogli di calcolo",
	} {
		e, ok := LookupCatalogSource(source)
		if !ok || e.Title.IT != title {
			t.Errorf("LookupCatalogSource(%q) = %q, %v; want %q", source, e.Title.IT, ok, title)
		}
	}
	for _, source := range []string{"", "custom", "recipe:calculator"} {
		if e, ok := LookupCatalogSource(source); ok {
			t.Errorf("LookupCatalogSource(%q) = %q, want none", source, e.Name)
		}
	}
}
