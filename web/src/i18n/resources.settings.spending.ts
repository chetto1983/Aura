// Spending and limits, and the words the administration's forms share.

export const spendingEn = {
  spending: {
    total: 'Spending',
    lastDays: 'Last 12 days',
    topSpenders: 'Who has spent most, all time',
    cap: 'Monthly limit for services',
    capHelp: 'In dollars, for voice, search and reading pictures.',
    managementKey: 'OpenRouter management key',
    managementKeyHelp:
      "Aura uses it to create each person's key and to read what was spent. It can't run models.",
    perAnswer: 'For each answer',
    steps: 'Steps at most',
    stepsHelp: 'How many moves Aura may make for one answer (usually 25).',
    time: 'Time at most',
    timeHelp: 'In seconds, the tools it uses included (usually 300).',
  },
  form: {
    loading: 'Loading…',
    loadError: "Couldn't read these settings. Try again.",
    save: 'Save',
    saved: 'Saved.',
    saveError:
      'Not everything is confirmed as saved: {{message}}. Your changes are still here, and saving again is safe.',
    resetError: "Couldn't restore the default: {{message}}",
    rereadError:
      "The default is restored, but the settings couldn't be read again: {{message}}. Reload the page to see it.",
  },
  key: {
    saved: 'Saved',
    notSet: 'Not set',
    change: 'Change',
    changeLabel: 'Change: {{label}}',
  },
  names: {
    here: 'Saved here',
    default: 'Default',
    reset: 'Reset {{label}}',
  },
} as const;

export const spendingIt = {
  spending: {
    total: 'Spesa',
    lastDays: 'Ultimi 12 giorni',
    topSpenders: 'Chi ha speso di più, da sempre',
    cap: 'Limite mensile dei servizi',
    capHelp: 'In dollari, per voce, ricerca e lettura delle immagini.',
    managementKey: 'Chiave di gestione di OpenRouter',
    managementKeyHelp:
      'Aura la usa per creare la chiave di ogni persona e leggere quanto è stato speso. Non può usare i modelli.',
    perAnswer: 'Per ogni risposta',
    steps: 'Passaggi al massimo',
    stepsHelp: 'Quante mosse può fare Aura per una risposta (di solito 25).',
    time: 'Tempo al massimo',
    timeHelp: 'In secondi, strumenti compresi (di solito 300).',
  },
  form: {
    loading: 'Caricamento…',
    loadError: 'Non sono riuscita a leggere queste impostazioni. Riprova.',
    save: 'Salva',
    saved: 'Salvato.',
    saveError:
      'Non risulta salvato tutto: {{message}}. Le modifiche sono ancora qui e salvare di nuovo è sicuro.',
    resetError: 'Non sono riuscita a ripristinare il valore predefinito: {{message}}',
    rereadError:
      'Il valore predefinito è ripristinato, ma non ho potuto rileggere le impostazioni: {{message}}. Ricarica la pagina per vederlo.',
  },
  key: {
    saved: 'Salvata',
    notSet: 'Non impostata',
    change: 'Cambia',
    changeLabel: 'Cambia: {{label}}',
  },
  names: {
    here: 'Salvato qui',
    default: 'Predefinito',
    reset: 'Ripristina {{label}}',
  },
} as const;
