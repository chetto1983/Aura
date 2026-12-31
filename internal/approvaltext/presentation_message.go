package approvaltext

import (
	"strings"
	"unicode/utf8"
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
}

// messageValues says in words the values of the arguments that hold one of a few: any other argument
// is text, and a mail that says "true" is not a yes.
var messageValues = map[string]map[string]string{
	"without_attachments": yesNo,
	"reply_all":           yesNo,
	"no_quote":            yesNo,
	"all_day":             yesNo,
	"series":              yesNo,
	"draft_only":          yesNo,
	"response":            {"accepted": "accettato", "tentative": "forse", "declined": "rifiutato"},
}

var yesNo = map[string]string{"true": "sì", "false": "no"}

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
