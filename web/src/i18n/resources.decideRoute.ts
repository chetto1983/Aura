// The decision model's route control (Services page): off, the local sidecar, or an OpenRouter model.

export const decideRouteEn = {
  decideRoute: {
    heading: 'Decision model for documents',
    body: 'Reads the documents that arrive and fills in their fields, such as type and date. What stays empty is asked to the chat model, even when this one is off. The choice applies at once, with no restart.',
    label: 'Decision model route',
    model: 'Decision model',
    off: 'Off',
    local: 'Local',
    openrouter: 'OpenRouter',
    localMissing: 'Local model not installed on this appliance',
    localCaption:
      'd1-3B by Liquid AI, LFM 1.0 licence: commercial use is granted under 10 million dollars of annual revenue',
    licence: 'Read the licence',
    useLocal: 'Use the local model',
    useOff: 'Turn the decision model off',
    openrouterCaption: 'The beginning of each document is sent to OpenRouter.',
  },
};

export const decideRouteIt = {
  decideRoute: {
    heading: 'Modello di decisione per i documenti',
    body: 'Legge i documenti che arrivano e ne compila i campi, come il tipo e la data. Quello che resta vuoto lo chiede al modello della chat, anche quando questo è spento. La scelta vale subito, senza riavvio.',
    label: 'Percorso del modello di decisione',
    model: 'Modello di decisione',
    off: 'Spento',
    local: 'Locale',
    openrouter: 'OpenRouter',
    localMissing: 'Modello locale non installato su questo apparecchio',
    localCaption:
      'd1-3B di Liquid AI, licenza LFM 1.0: uso commerciale concesso sotto i 10 milioni di dollari di fatturato annuo',
    licence: 'Leggi la licenza',
    useLocal: 'Usa il modello locale',
    useOff: 'Spegni il modello di decisione',
    openrouterCaption: "L'inizio di ogni documento viene mandato a OpenRouter.",
  },
};
