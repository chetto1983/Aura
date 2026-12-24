// The embedding route card (spec §4, §10): the preview a route change must pass, and where
// every stored vector stands against the space Aura reads in.

export const embeddingRouteEn = {
  embeddingRoute: {
    changed:
      'This route differs from the one Aura runs. Preview it to see what the change costs, then confirm it.',
    preview: 'Preview change',
    previewing: 'Measuring the route…',
    previewFailed: 'The preview failed: {{message}}',
    heading: 'What this change does',
    target: 'Target space',
    width: 'Vector width',
    widthValue: '{{native}}, stored at {{stored}}',
    widthWarning:
      'Wider than stored: vectors are truncated, which is valid only for Matryoshka-trained models.',
    speed: 'Measured speed',
    speedValue: '{{chars}} characters per second',
    work: 'To re-embed',
    workValue: '{{rows}} records, {{chars}} characters (about {{tokens}} tokens)',
    duration: 'Estimated time',
    durationValue: 'about {{minutes}} min',
    cost: 'Estimated cost',
    costValue: 'about ${{usd}}',
    costLocal: 'No charge: a local model',
    costUnknown: 'Unknown: the catalogue publishes no price for this model',
    limit: 'Input limit',
    limitValue: '{{tokens}} tokens',
    cut_one: '{{count}} stored passage exceeds it and will be cut',
    cut_other: '{{count}} stored passages exceed it and will be cut',
    lexical:
      'Until each family is re-embedded, memory and documents are served by keyword search only.',
    uncalibrated:
      'Relevance thresholds are uncalibrated for this model in memory, documents or both: there it may abstain too often or too rarely.',
    confirm: 'I understand: switch the route and re-embed everything',
    apply: 'Apply and restart',
    applying: 'Applying…',
    applyFailed: 'The change was not applied: {{message}}',
    spaceChanged: 'The route’s space changed since the preview. Preview it again.',
    restarting: 'Aura is restarting on the new route. This page reloads when it is back.',
    restartTimedOut: 'Aura has not come back yet. Reload the page in a moment.',
    restartRequired: 'Saved. Restart Aura to switch to the new route.',
    refusals: {
      no_route: 'No embedding route is set: the local sidecar address is empty.',
      key_missing: 'This cloud route needs an OpenRouter key, and none is configured.',
      endpoint_key_missing:
        'This endpoint has no key saved. Enter it in Endpoint API key, press Save and preview again.',
      probe_failed: 'The route did not answer: {{detail}}',
      width_too_narrow: 'The model answers narrower vectors than Aura stores; it cannot be used.',
      input_limit_too_small:
        'The model takes fewer than 2,048 tokens per input; passages would be cut.',
    },
    space: {
      heading: 'Embedding space',
      body: 'Where every stored vector stands against the space Aura reads in. A family with a vector in another space is served by keyword search until it is re-embedded.',
      loading: 'Reading the embedding state…',
      error: 'The embedding state could not be read.',
      spaceError: 'Aura cannot name its embedding space: {{message}}',
      current: 'Current space',
      uncalibrated:
        'Relevance thresholds are uncalibrated for this model in memory, documents or both.',
      noTenants: 'No identity has memory or documents yet.',
      tenant: 'Identity {{id}}',
      dense: 'Dense',
      lexical: 'Keyword only',
      lexicalFamilies_one: '{{count}} family keyword only',
      lexicalFamilies_other: '{{count}} families keyword only',
      stuck: 'Documents still in another space',
      ingestErrors_one: 'The ingest reported {{count}} error.',
      ingestErrors_other: 'The ingest reported {{count}} errors.',
      columns: {
        inSpace: 'In space',
        otherSpace: 'Other space',
        noVector: 'No vector',
        rejected: 'Refused',
      },
      families: { memory: 'Memory', documents: 'Documents' },
      types: {
        FACT: 'Facts',
        ConversationTurn: 'Conversation turns',
        ReasoningTrace: 'Reasoning traces',
        Passage: 'Passages',
        IndexedDocument: 'Document cards',
      },
    },
  },
};

export const embeddingRouteIt = {
  embeddingRoute: {
    changed:
      'Questo percorso è diverso da quello che Aura usa. Guarda l’anteprima per vedere quanto costa il cambio, poi confermalo.',
    preview: 'Anteprima del cambio',
    previewing: 'Misuro il percorso…',
    previewFailed: 'L’anteprima non è riuscita: {{message}}',
    heading: 'Cosa fa questo cambio',
    target: 'Spazio di destinazione',
    width: 'Larghezza dei vettori',
    widthValue: '{{native}}, salvati a {{stored}}',
    widthWarning:
      'Più larghi di quelli salvati: i vettori vengono troncati, cosa valida solo per modelli addestrati Matryoshka.',
    speed: 'Velocità misurata',
    speedValue: '{{chars}} caratteri al secondo',
    work: 'Da ricalcolare',
    workValue: '{{rows}} record, {{chars}} caratteri (circa {{tokens}} token)',
    duration: 'Tempo stimato',
    durationValue: 'circa {{minutes}} min',
    cost: 'Costo stimato',
    costValue: 'circa ${{usd}}',
    costLocal: 'Nessun costo: modello locale',
    costUnknown: 'Sconosciuto: il catalogo non pubblica un prezzo per questo modello',
    limit: 'Limite di input',
    limitValue: '{{tokens}} token',
    cut_one: '{{count}} passaggio salvato lo supera e verrà tagliato',
    cut_other: '{{count}} passaggi salvati lo superano e verranno tagliati',
    lexical:
      'Finché ogni famiglia non è ricalcolata, memoria e documenti rispondono solo con la ricerca per parole chiave.',
    uncalibrated:
      'Con questo modello le soglie di rilevanza non sono calibrate per la memoria, per i documenti o per entrambi: lì può astenersi troppo o troppo poco.',
    confirm: 'Ho capito: cambia il percorso e ricalcola tutto',
    apply: 'Applica e riavvia',
    applying: 'Applico…',
    applyFailed: 'Il cambio non è stato applicato: {{message}}',
    spaceChanged: 'Lo spazio del percorso è cambiato dopo l’anteprima. Rifai l’anteprima.',
    restarting: 'Aura si sta riavviando sul nuovo percorso. La pagina si ricarica quando torna.',
    restartTimedOut: 'Aura non è ancora tornata. Ricarica la pagina tra poco.',
    restartRequired: 'Salvato. Riavvia Aura per passare al nuovo percorso.',
    refusals: {
      no_route: 'Nessun percorso embedding: l’indirizzo del sidecar locale è vuoto.',
      key_missing:
        'Questo percorso cloud richiede una chiave OpenRouter, e non ce n’è una configurata.',
      endpoint_key_missing:
        'Questo endpoint non ha una chiave salvata. Inseriscila in Chiave API dell’endpoint, premi Salva e ripeti l’anteprima.',
      probe_failed: 'Il percorso non ha risposto: {{detail}}',
      width_too_narrow:
        'Il modello produce vettori più stretti di quelli che Aura salva: non si può usare.',
      input_limit_too_small:
        'Il modello accetta meno di 2.048 token per input: i passaggi verrebbero tagliati.',
    },
    space: {
      heading: 'Spazio degli embedding',
      body: 'Dove si trova ogni vettore salvato rispetto allo spazio in cui Aura legge. Una famiglia con un vettore in un altro spazio risponde con la ricerca per parole chiave finché non è ricalcolata.',
      loading: 'Leggo lo stato degli embedding…',
      error: 'Non riesco a leggere lo stato degli embedding.',
      spaceError: 'Aura non riesce a nominare il suo spazio di embedding: {{message}}',
      current: 'Spazio attuale',
      uncalibrated:
        'Le soglie di rilevanza non sono calibrate per questo modello nella memoria, nei documenti o in entrambi.',
      noTenants: 'Nessuna identità ha ancora memoria o documenti.',
      tenant: 'Identità {{id}}',
      dense: 'Semantica',
      lexical: 'Solo parole chiave',
      lexicalFamilies_one: '{{count}} famiglia solo parole chiave',
      lexicalFamilies_other: '{{count}} famiglie solo parole chiave',
      stuck: 'Documenti ancora in un altro spazio',
      ingestErrors_one: 'L’ingestione ha segnalato {{count}} errore.',
      ingestErrors_other: 'L’ingestione ha segnalato {{count}} errori.',
      columns: {
        inSpace: 'Nello spazio',
        otherSpace: 'Altro spazio',
        noVector: 'Senza vettore',
        rejected: 'Rifiutati',
      },
      families: { memory: 'Memoria', documents: 'Documenti' },
      types: {
        FACT: 'Fatti',
        ConversationTurn: 'Turni di conversazione',
        ReasoningTrace: 'Tracce di ragionamento',
        Passage: 'Passaggi',
        IndexedDocument: 'Schede dei documenti',
      },
    },
  },
};
