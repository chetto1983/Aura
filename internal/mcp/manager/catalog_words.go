package manager

// LocalText is a text in the cockpit's two languages.
type LocalText struct {
	IT string `json:"it"`
	EN string `json:"en"`
}

// catalogWord is what a person reads about a bundled connector: its name, one plain sentence, and
// the name of its drawing (web/src/governance/connectors/connectorView.ts).
type catalogWord struct {
	Title LocalText
	About LocalText
	Icon  string
}

// catalogWords holds words and never behaviour, keyed by catalogue entry name.
var catalogWords = map[string]catalogWord{
	"mail": {Icon: "mail",
		Title: LocalText{IT: "Posta, calendario e contatti", EN: "Mail, calendar and contacts"},
		About: LocalText{IT: "Aura legge e scrive la tua posta, gli appuntamenti e i contatti.",
			EN: "Aura reads and writes your mail, appointments and contacts."}},
	"crm": {Icon: "handshake",
		Title: LocalText{IT: "Clienti e trattative", EN: "Customers and deals"},
		About: LocalText{IT: "Aziende, persone, trattative e note, in comune con chi usa questa Aura.",
			EN: "Companies, people, deals and notes, shared by everyone on this Aura."}},
	"whatsapp": {Icon: "message-circle",
		Title: LocalText{IT: "WhatsApp", EN: "WhatsApp"},
		About: LocalText{IT: "Aura legge le tue chat e scrive messaggi per te.",
			EN: "Aura reads your chats and writes messages for you."}},
	"browser": {Icon: "globe",
		Title: LocalText{IT: "Browser", EN: "Browser"},
		About: LocalText{IT: "Aura apre i siti, legge le pagine e compila moduli.",
			EN: "Aura opens sites, reads pages and fills in forms."}},
	"memory": {Icon: "brain",
		Title: LocalText{IT: "Memoria", EN: "Memory"},
		About: LocalText{IT: "Quello che Aura ricorda di te e del tuo lavoro.",
			EN: "What Aura remembers about you and your work."}},
	"gridcraft": {Icon: "table-2",
		Title: LocalText{IT: "Fogli di calcolo", EN: "Spreadsheets"},
		About: LocalText{IT: "Aura crea e modifica fogli con le formule.",
			EN: "Aura makes and edits sheets with formulas."}},
	"wordcraft": {Icon: "file-pen",
		Title: LocalText{IT: "Documenti Word", EN: "Word documents"},
		About: LocalText{IT: "Aura scrive e modifica documenti Word.",
			EN: "Aura writes and edits Word documents."}},
	"deckcraft": {Icon: "presentation",
		Title: LocalText{IT: "Presentazioni", EN: "Slides"},
		About: LocalText{IT: "Aura prepara diapositive e le esporta.",
			EN: "Aura prepares slides and exports them."}},
	"pdfcraft": {Icon: "file-text",
		Title: LocalText{IT: "PDF", EN: "PDF"},
		About: LocalText{IT: "Aura unisce, divide, compila e oscura i PDF.",
			EN: "Aura merges, splits, fills in and redacts PDFs."}},
	"photocraft": {Icon: "image",
		Title: LocalText{IT: "Foto e immagini", EN: "Photos and images"},
		About: LocalText{IT: "Aura ritocca foto e immagini a livelli.",
			EN: "Aura edits photos and layered images."}},
	"filmcraft": {Icon: "clapperboard",
		Title: LocalText{IT: "Video", EN: "Video"},
		About: LocalText{IT: "Aura taglia e monta i video.", EN: "Aura cuts and edits videos."}},
}
