// The Models page: its rows, and the picker's words where the technical ones would be.

export const modelsPageEn = {
  modelsPage: {
    conversation: 'Conversation',
    media: 'Images, video and voice',
    service: 'Service',
    model: 'Model',
    key: 'Key',
    address: 'Address',
    keyHelp: "Anthropic's key for everyone's chat. Save it to see the models.",
    images: 'Images',
    video: 'Video',
    listening: 'Listening',
    voice: 'Voice',
    timbre: 'Tone of voice',
    onComputer: 'On Aura’s computer',
    online: 'Online',
    mediaHelp: 'Runs on OpenRouter with each person’s own key, whatever the conversation uses.',
    waiting: 'A change is waiting for Aura to restart.',
    picker: {
      loading: 'Reading the list…',
      error: "Couldn't read the list: {{message}}. Type the name yourself.",
      notPublished: 'not in the list',
      count_one: '{{count}} to choose from',
      count_other: '{{count}} to choose from',
      noCharge: 'no charge per use',
      imageUnits: '{{price}} per million image units',
    },
  },
} as const;

export const modelsPageIt = {
  modelsPage: {
    conversation: 'Conversazione',
    media: 'Immagini, video e voce',
    service: 'Servizio',
    model: 'Modello',
    key: 'Chiave',
    address: 'Indirizzo',
    keyHelp: 'La chiave di Anthropic per la chat di tutti. Salvala per vedere i modelli.',
    images: 'Immagini',
    video: 'Video',
    listening: 'Ascolto',
    voice: 'Voce',
    timbre: 'Timbro',
    onComputer: 'Sul computer di Aura',
    online: 'In rete',
    mediaHelp:
      'Usa OpenRouter con la chiave di ogni persona, qualunque servizio usi la conversazione.',
    waiting: 'Una modifica aspetta il riavvio di Aura.',
    picker: {
      loading: 'Sto leggendo l’elenco…',
      error: 'Non riesco a leggere l’elenco: {{message}}. Scrivi tu il nome.',
      notPublished: 'non è nell’elenco',
      count_one: '{{count}} scelta',
      count_other: '{{count}} scelte',
      noCharge: 'nessun costo a consumo',
      imageUnits: '{{price}} per milione di unità immagine',
    },
  },
} as const;
