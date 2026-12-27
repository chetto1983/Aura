// The Services page: what runs for Aura, and where.

export const servicesPageEn = {
  servicesPage: {
    listening: 'Listening',
    voice: 'Voice',
    memory: 'Memory and search',
    documents: 'Sorting documents',
    state: {
      running: 'Running',
      starting: 'Starting',
      stopped: 'Stopped',
      notNeeded: 'Not needed: online is used',
      check: 'Needs a look',
      checking: 'Checking…',
    },
    readError: "Couldn't read whether it is running.",
    notAnswering:
      'The service is on but does not answer. The first time it can take a few minutes.',
    missing: 'The service is not installed on this computer.',
    startFailed: "The service didn't start: restart Aura to try again.",
    route: { here: "On Aura's computer", online: 'Online', off: 'Off' },
    savedRoutePending: 'Saved. The new search route is still to be applied.',
    endpointKeyHelp: 'Sent only to the address above, never to OpenRouter.',
  },
} as const;

export const servicesPageIt = {
  servicesPage: {
    listening: 'Ascolto',
    voice: 'Voce',
    memory: 'Memoria e ricerca',
    documents: 'Smistamento dei documenti',
    state: {
      running: 'In funzione',
      starting: 'Si sta avviando',
      stopped: 'Fermo',
      notNeeded: 'Non serve: si usa in rete',
      check: 'Da controllare',
      checking: 'Controllo…',
    },
    readError: 'Non sono riuscita a leggere se è in funzione.',
    notAnswering:
      'Il servizio è acceso ma non risponde. Può metterci qualche minuto la prima volta.',
    missing: 'Il servizio non è installato su questo computer.',
    startFailed: 'Il servizio non è partito: riavvia Aura per riprovare.',
    route: { here: 'Sul computer di Aura', online: 'In rete', off: 'Spenta' },
    savedRoutePending: 'Salvato. Il nuovo percorso di ricerca è ancora da applicare.',
    endpointKeyHelp: 'Inviata solo all’indirizzo qui sopra, mai a OpenRouter.',
  },
} as const;
