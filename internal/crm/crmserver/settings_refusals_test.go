//go:build db_integration

package crmserver_test

// What the settings say when they refuse, in our words: the replay compares only that both refuse.

import (
	"regexp"
	"strings"
	"testing"
)

// settingsRefusalWords are the words expected of some refused steps of the settings' scenarios.
var settingsRefusalWords = map[string]string{
	"member-changes-nothing#01": "Solo un amministratore può cambiare i campi e le opzioni del CRM.",
	"currency#04":               "Valuta: serve il codice di una valuta, come EUR o USD.",
	"stages-edit#02":            `Le opzioni di "Fase" sono cambiate mentre le modificavi: ricaricale e riprova.`,
	"options-old-list#02":       `Le opzioni di "Zona" sono cambiate mentre le modificavi: ricaricale e riprova.`,
	"field-name-taken#01":       `Nome: esiste già un campo "Zona" in Aziende.`,
	"field-name-length#07":      "Nome: non può superare 50 caratteri.",
	"options-names-refused#05":  `Opzioni: il nome di "Nord" non può superare 255 caratteri.`,
	"field-limit#01":            "Campi: Persone ha già 50 campi, il massimo.",
	"field-choices#08":          "Opzioni: al massimo 50 per campo.",
	"options-limit#01":          "Opzioni: al massimo 50 per campo.",
}

var (
	// An id as it is, or as a replay marks it.
	anIDSaid = regexp.MustCompile(`<(?:id|uuid) \d+>|\b[0-9a-hjkmnp-tv-z]{26}\b|\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-`)
	english  = regexp.MustCompile(`(?i)\b(?:the|is|are|be|must|cannot|field|required|invalid|already|not|found|allowed|of|to|and|only)\b`)
	// What a person wrote is quoted back, in whatever language.
	quoted = regexp.MustCompile(`"[^"]*"`)
)

// notForAPerson is the first id or English word of a sentence, empty when it has none.
func notForAPerson(said string) string {
	if id := anIDSaid.FindString(said); id != "" {
		return id
	}
	return english.FindString(quoted.ReplaceAllString(said, ""))
}

// checkRefusedSettings holds what the routes of the settings said when they refused.
func checkRefusedSettings(t *testing.T, answered map[string]answer) {
	t.Helper()
	if answered == nil {
		return
	}
	for step, want := range settingsRefusalWords {
		got := answered["scenarios/settings-"+step]
		if said := toldBy(&got); said != want {
			t.Errorf("%s says %q, want %q", step, said, want)
		}
	}
	checked := 0
	for step, got := range answered {
		// A tool's refusal among these steps is of a record's write, not of the settings.
		if !got.IsError || routeBody(&got) == nil {
			continue
		}
		checked++
		said := toldBy(&got)
		if found := notForAPerson(said); said == "" || found != "" {
			t.Errorf("%s says %q, with %q", step, said, found)
		}
	}
	if checked < len(settingsRefusalWords) {
		t.Errorf("only %d refusals of the settings were looked at", checked)
	}
}

func TestAnIDOrEnglishInARefusalIsSeen(t *testing.T) {
	t.Parallel()
	for _, said := range []string{
		"Il campo 01maxk2t374agzbfscxpjbxcaf non c'è.", "Il record <id 3> non c'è.", "The field is required.",
		"currency_code must be an uppercase ISO 4217 code.",
	} {
		if notForAPerson(said) == "" {
			t.Errorf("%q is taken for a person's", said)
		}
	}
	for _, said := range []string{`Opzioni: il nome di "The field of 01" non può essere vuoto.`, "Zona: " + strings.Repeat("a", 50) + " non c'è."} {
		if found := notForAPerson(said); found != "" {
			t.Errorf("%q is refused for %q", said, found)
		}
	}
}
