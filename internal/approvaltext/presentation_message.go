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
}

// messageHead heads the card of a message that leaves, with the part of the tool's name that says
// what it leaves through.
func messageHead(tool string) string {
	head := "Messaggio da inviare"
	if server, _, ok := strings.Cut(tool, "__"); ok && server != "" {
		head += " (" + server + ")"
	}
	return head + "\n"
}

// messageArgs is a message's arguments under their names in words, a yes or a no said as one.
func messageArgs(args string) string {
	if args == "" || args == noArgs {
		return args
	}
	parsed := parseGatewayArgs(args)
	for i, a := range parsed {
		if words, ok := messageFields[a.Name]; ok {
			parsed[i].Name = words
		}
		switch a.Value {
		case "true":
			parsed[i].Value = "sì"
		case "false":
			parsed[i].Value = "no"
		}
	}
	return joinArgs(parsed, -1, utf8.RuneLen)
}
