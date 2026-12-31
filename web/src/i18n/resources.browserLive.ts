// The `browserLive.*` bundle: the live view of an agent-browser session (prd.md §12).

export const browserLiveEn = {
  browserLive: {
    title: 'Browser',
    card: {
      label: 'Browser session',
      open: 'Open',
      opening: 'Opening {{site}}',
      openingNowhere: 'Opening a page',
      reading: 'Reading {{site}}',
      readingNowhere: 'Reading the page',
      filling: 'Filling in {{site}}',
      fillingNowhere: 'Filling in the page',
      using: 'Using {{site}}',
      usingNowhere: 'Using the browser',
      paused: "Paused: you're in control",
      openOn: 'Open on {{site}}',
      openOnNowhere: 'Open',
      closed: 'Closed',
      failed: "Couldn't open the page",
    },
    panel: { close: 'Close the browser', resize: 'Resize the browser' },
    keyboard: 'Show keyboard',
    stageLabel: 'Browser page',
    frameAlt: 'The page open in the browser',
    connecting: 'Connecting to the browser…',
    control: {
      aura: 'Aura is working',
      yours: "You're in control",
      take: 'Take control',
      release: 'Hand back',
      releaseToAura: 'Hand back to Aura',
    },
    notice: {
      text: "What you type goes to the page, not to the model. If you sign in to a site, the sign-in stays saved in your space, where Aura's tools can use it.",
      understood: 'Got it',
    },
    ended: {
      closed: 'Aura closed the browser.',
      takenOver: 'Open in another window.',
      disconnected: 'Connection lost.',
    },
  },
};

export const browserLiveIt = {
  browserLive: {
    title: 'Navigatore',
    card: {
      label: 'Sessione browser',
      open: 'Apri',
      opening: 'Sta aprendo {{site}}',
      openingNowhere: 'Sta aprendo una pagina',
      reading: 'Sta leggendo {{site}}',
      readingNowhere: 'Sta leggendo la pagina',
      filling: 'Sta compilando {{site}}',
      fillingNowhere: 'Sta compilando la pagina',
      using: 'Sta usando {{site}}',
      usingNowhere: 'Sta usando il navigatore',
      paused: 'In pausa: il controllo è tuo',
      openOn: 'Aperto su {{site}}',
      openOnNowhere: 'Aperto',
      closed: 'Chiuso',
      failed: 'Non è riuscita ad aprire la pagina',
    },
    panel: { close: 'Chiudi il navigatore', resize: 'Ridimensiona il navigatore' },
    keyboard: 'Mostra tastiera',
    stageLabel: 'Pagina del navigatore',
    frameAlt: 'La pagina aperta nel navigatore',
    connecting: 'Mi collego al navigatore…',
    control: {
      aura: 'Lavora Aura',
      yours: 'Il controllo è tuo',
      take: 'Prendi il controllo',
      release: 'Riconsegna',
      releaseToAura: 'Riconsegna ad Aura',
    },
    notice: {
      text: "Quello che scrivi va alla pagina, non al modello. Se accedi a un sito, l'accesso resta salvato nel tuo spazio, dove gli strumenti di Aura possono usarlo.",
      understood: 'Ho capito',
    },
    ended: {
      closed: 'Aura ha chiuso il navigatore.',
      takenOver: "Aperto in un'altra finestra.",
      disconnected: 'Collegamento interrotto.',
    },
  },
};
