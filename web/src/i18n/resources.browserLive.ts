// The `browserLive.*` bundle: the live view of an agent-browser session (prd.md §12).

export const browserLiveEn = {
  browserLive: {
    title: 'Browser',
    card: {
      open: 'Open',
      opening: 'Opening {{site}}',
      openingNowhere: 'Opening a page',
      reading: 'Reading {{site}}',
      readingNowhere: 'Reading the page',
      filling: 'Filling in a form on {{site}}',
      fillingNowhere: 'Filling in a form',
      using: 'Using {{site}}',
      usingNowhere: 'Using the browser',
      paused: "Paused: you're in control",
      openOn: 'Page open on {{site}}',
      openOnNowhere: 'Page open',
      closed: 'Closed',
      failed: "Couldn't open the page",
    },
    // A browser call's line in the list of a turn's steps, as the other tools are named there.
    step: {
      opening: 'Page opening',
      reading: 'Page read',
      filling: 'Form filling',
      using: 'Browser use',
    },
    panel: { close: 'Close the browser', resize: 'Resize the browser' },
    keyboard: 'Show keyboard',
    typeHere: 'Type into the page',
    stageLabel: 'Browser page',
    frameAlt: 'The page open in the browser',
    connecting: 'Connecting to the browser…',
    back: 'Previous page',
    missed: {
      press: "That didn't get through. Try again.",
      text: "Some of what you typed didn't get through.",
    },
    /** What the chat says for a person who has handed the page back. */
    handedBack: "I'm done in the browser, go on.",
    control: {
      aura: 'Aura is in control',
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
    again: { takenOver: 'Bring it here', disconnected: 'Try again' },
  },
};

export const browserLiveIt = {
  browserLive: {
    title: 'Navigatore',
    card: {
      open: 'Apri',
      opening: 'Sta aprendo {{site}}',
      openingNowhere: 'Sta aprendo una pagina',
      reading: 'Sta leggendo {{site}}',
      readingNowhere: 'Sta leggendo la pagina',
      filling: 'Sta compilando un modulo su {{site}}',
      fillingNowhere: 'Sta compilando un modulo',
      using: 'Sta usando {{site}}',
      usingNowhere: 'Sta usando il navigatore',
      paused: 'In pausa: il controllo è tuo',
      openOn: 'Aperto su {{site}}',
      openOnNowhere: 'Aperto',
      closed: 'Chiuso',
      failed: 'Non è riuscita ad aprire la pagina',
    },
    step: {
      opening: 'Apertura di una pagina',
      reading: 'Lettura di una pagina',
      filling: 'Compilazione di un modulo',
      using: 'Uso del navigatore',
    },
    panel: { close: 'Chiudi il navigatore', resize: 'Ridimensiona il navigatore' },
    keyboard: 'Mostra tastiera',
    typeHere: 'Scrivi nella pagina',
    stageLabel: 'Pagina del navigatore',
    frameAlt: 'La pagina aperta nel navigatore',
    connecting: 'Mi collego al navigatore…',
    back: 'Pagina precedente',
    missed: {
      press: 'Il comando non è arrivato. Riprova.',
      text: 'Parte del testo non è arrivata.',
    },
    handedBack: 'Ho finito nel navigatore, continua.',
    control: {
      aura: 'Il controllo è di Aura',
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
    again: { takenOver: 'Riportalo qui', disconnected: 'Riprova' },
  },
};
