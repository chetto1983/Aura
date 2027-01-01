package approvaltext

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-playground/locales/it"
)

// messageFields names a message's arguments in words, by the argument's own name whichever server
// takes it. The cockpit has the same words (web/src/i18n/resources.approval.ts, message.fields); an
// argument not here keeps its name on both.
var messageFields = map[string]string{
	"from":                "Da",
	"to":                  "A",
	"recipient":           "A",
	"recipients":          "A",
	"cc":                  "Cc",
	"bcc":                 "Ccn",
	"subject":             "Oggetto",
	"original_subject":    "Mail originale",
	"draft":               "Bozza",
	"body":                "Testo",
	"html_body":           "Testo",
	"message":             "Testo",
	"text":                "Testo",
	"attachments":         "Allegati",
	"without_attachments": "Senza allegati",
	"reply_all":           "Rispondi a tutti",
	"no_quote":            "Senza il testo originale",
	"send_at":             "Quando",
	"summary":             "Titolo",
	"description":         "Descrizione",
	"guests":              "Invitati",
	"location":            "Luogo",
	"event":               "Evento",
	"calendar":            "Calendario",
	"account":             "Account",
	"start":               "Inizio",
	"end":                 "Fine",
	"all_day":             "Tutto il giorno",
	"series":              "Tutte le date",
	"response":            "Risposta",
	"from_name":           "Nome di chi scrive",
	"draft_only":          "Solo bozza",
	"time_zone":           "Fuso orario",
	"private":             "Privato",
	"show_as":             "Mostra come",
	"reminder_minutes":    "Avviso, minuti prima",
	"no_reminder":         "Senza avviso",
	"repeat":              "Si ripete",
	"through":             "Spedito da",
}

// mailOrder is how a mail is read, by the names of its arguments.
var mailOrder = []string{"from", "to", "recipient", "recipients", "cc", "bcc", "subject", "original_subject", "body", "html_body", "message", "text"}

// InMailOrder sorts the arguments of a message as a mail is read: who it is from and to, its subject and
// its text, then everything else in the order the call has it.
func InMailOrder(args []GatewayArg) {
	rank := func(a GatewayArg) int {
		if at := slices.Index(mailOrder, a.Name); at >= 0 {
			return at
		}
		return len(mailOrder)
	}
	slices.SortStableFunc(args, func(a, b GatewayArg) int { return rank(a) - rank(b) })
}

// messageValues says in words the values of the arguments that hold one of a few: any other argument
// is text, and a mail that says "true" is not a yes.
var messageValues = map[string]map[string]string{
	"without_attachments": yesNo,
	"reply_all":           yesNo,
	"no_quote":            yesNo,
	"all_day":             yesNo,
	"series":              yesNo,
	"private":             yesNo,
	"no_reminder":         yesNo,
	"draft_only":          yesNo,
	"response":            {"accepted": "accettato", "tentative": "forse", "declined": "rifiutato"},
}

var yesNo = map[string]string{"true": "sì", "false": "no"}

// messageTimes are the arguments that hold a day, or a day and an hour, written for a machine.
var messageTimes = map[string]bool{"start": true, "end": true, "send_at": true}

var italian = it.New()

// timeInWords is "7 gen 2027, 10:00", with an offset as written, since the card does not know the
// person's zone; a value that is no day or instant stays as it is.
func timeInWords(value string) string {
	for layout, rest := range map[string]string{
		time.DateOnly: "", "2006-01-02T15:04": ", 15:04", "2006-01-02T15:04:05": ", 15:04", time.RFC3339: ", 15:04 (Z07:00)",
	} {
		if at, err := time.Parse(layout, value); err == nil {
			return italian.FmtDateMedium(at) + strings.Replace(at.Format(rest), "(Z)", "(UTC)", 1)
		}
	}
	return value
}

// messageHeads titles a message by its kind (tools.Spec.MessageKind): a forward sends the whole
// original, and must not read as the reply it looks like.
var messageHeads = map[string]string{
	"new":               "Messaggio da inviare",
	"reply":             "Risposta da inviare",
	"forward":           "Messaggio da inoltrare",
	"invitation":        "Invito da inviare",
	"invitation_update": "Invito aggiornato da inviare",
	"invitation_answer": "Risposta a un invito",
}

// messageHead heads the card of a message that leaves, with the part of the tool's name that says
// what it leaves through; the whole name when the server does not say what kind it is.
func messageHead(kind, tool string) string {
	head, known := messageHeads[kind]
	if !known {
		return messageHeads["new"] + " (" + tool + ")\n"
	}
	if server, _, ok := strings.Cut(tool, "__"); ok && server != "" {
		head += " (" + server + ")"
	}
	return head + "\n"
}

// messageArgs is a message's arguments under their names in words. Two that would read the same keep
// their own names beside the word.
func messageArgs(args string) string {
	if args == "" || args == noArgs {
		return args
	}
	parsed := parseGatewayArgs(args)
	words := make([]string, len(parsed))
	uses := map[string]int{}
	for i, a := range parsed {
		words[i] = a.Name
		if word, ok := messageFields[a.Name]; ok {
			words[i] = word
		}
		uses[words[i]]++
		if value, ok := messageValues[a.Name][a.Value]; ok {
			parsed[i].Value = value
		} else if messageTimes[a.Name] {
			parsed[i].Value = timeInWords(a.Value)
		}
	}
	for i, word := range words {
		if uses[word] > 1 && word != "" {
			word += " (" + parsed[i].Name + ")"
		}
		parsed[i].Name = word
	}
	return joinArgs(parsed, -1, utf8.RuneLen)
}
