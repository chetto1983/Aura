export const chatEmptyEn = {
  thread: {
    heading: 'Ask Aura',
    body: 'Write below, or start from an idea.',
    proposals: {
      today: 'Today I would start here.',
      none: 'Nothing is waiting for you right now.',
      notNow: 'Not now',
    },
    starters: {
      research: {
        label: 'Research a topic',
        body: 'Research [topic] and compare the most reliable sources.',
      },
      file: {
        label: 'Analyze a file',
        body: "Analyze the file I'll attach and summarize the key findings.",
      },
      artifact: {
        label: 'Create a document',
        body: 'Create a [report/table/document] about [topic].',
      },
      automation: {
        label: 'Automate a task',
        body: 'Help me plan and automate [repeatable task].',
      },
    },
  },
  suggestionsLabel: 'Suggestions',
} as const;

export const chatEmptyIt = {
  thread: {
    heading: 'Chiedi ad Aura',
    body: "Scrivi qui sotto, o parti da un'idea.",
    proposals: {
      today: 'Oggi partirei da qui.',
      none: "Per ora non c'è niente che ti aspetti.",
      notNow: 'Non ora',
    },
    starters: {
      research: {
        label: 'Cerca un argomento',
        body: 'Cerca [argomento] e confronta le fonti più affidabili.',
      },
      file: {
        label: 'Analizza un file',
        body: 'Analizza il file che allegherò e riassumi i risultati principali.',
      },
      artifact: {
        label: 'Crea un documento',
        body: 'Crea un [rapporto/tabella/documento] su [argomento].',
      },
      automation: {
        label: "Automatizza un'attività",
        body: 'Aiutami a pianificare e automatizzare [attività ripetitiva].',
      },
    },
  },
  suggestionsLabel: 'Suggerimenti',
} as const;
