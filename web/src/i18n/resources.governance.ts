// The `governance.*` i18n feature bundle (Phase 28 read-only governance boards — MCP /
// Skills / Scheduler) — split out of resources.ts to keep that file under the 600-LOC cap
// (CLAUDE.md "no god class"), the resources.graph.ts / resources.display.ts precedent.
// Every key is from the 28-UI-SPEC §Copywriting Contract. resources.ts spreads
// governanceEn/governanceIt into each language's `translation` object. Add every key to
// BOTH en AND it — a missing key in either language is a defect.

import { pluginsEn, pluginsIt } from './resources.governance.plugins';
import { schedulerEn, schedulerIt } from './resources.governance.scheduler';
import { skillsEn, skillsIt } from './resources.governance.skills';
import { signInEn, signInIt } from './resources.signIn';

export const governanceEn = {
  signIn: signInEn,
  governance: {
    title: 'Governance',
    readOnlyBanner: 'Read-only — viewing only. Changes arrive in a later phase.',
    loading: 'Loading…',
    retry: 'Retry',
    closeAria: 'Close',
    resizeList: 'Resize the list column',
    detailEmpty: 'Select a row to see details',
    error:
      "Couldn't load this board. The service may be unavailable. Retry, or check the runtime status.",
    authExpired: 'Your session expired. Sign in again to continue.',
    pagination: {
      more: 'Show more',
      status: 'Showing {{shown}} of {{total}}',
    },
    rail: {
      label: 'Governance sections',
    },
    sections: {
      mcp: 'MCP servers',
      skills: 'Skills',
      plugins: 'Plugins',
      scheduler: 'Scheduler',
      audit: 'Audit',
    },
    mcp: {
      emptyHeading: 'No MCP servers configured',
      emptyBody:
        'No MCP servers yet. Add one with Add MCP server — pick a recipe or a custom command.',
      addServer: 'Add MCP server',
      status: {
        checking: 'Checking…',
        healthy: 'Healthy · {{count}} tools',
        timedOut: "Timed out — server didn't respond",
        error: 'Error — {{state}}',
      },
      redacted: 'redacted',
      connect: {
        heading: 'Link device',
        checking: 'Checking link status…',
        offline: 'WhatsApp bridge offline — start the aura-whatsapp service.',
        connected: 'Connected',
        unlink: 'Unlink',
        unlinkError: "Couldn't unlink. Try again.",
        scanInstructions:
          'On your phone open WhatsApp → Settings → Linked Devices → Link a Device, then scan this code.',
        qrAlt: 'WhatsApp linking QR code',
        qrExpiryNote:
          'A pairing code lasts about a minute. If scanning does nothing, ask for a new one.',
        newCode: 'New code',
        newCodeError: "Couldn't start a new pairing. Try again.",
      },
      detail: {
        source: 'Source',
        trust: 'Trust',
        riskPolicy: 'Risk policy',
        runtime: 'Runtime',
        startup: 'Startup',
        authStatus: 'Auth status',
        authorization: {
          title: 'Your authorization',
          authorized: 'Authorized for your identity',
          expired: 'Access expired: authorize again',
          notAuthorized:
            'This server authorizes each person separately. Connect to authorize it for you.',
          unsupported: 'This server takes no authorization flow.',
          connect: 'Connect',
          ownBrowser: 'Use your own browser',
          pasteHint: 'When the page fails to load, copy its address here',
          returnAddress: 'Return address',
          completeSignIn: 'Complete sign-in',
          reconnect: 'Re-authorize',
          disconnect: 'Disconnect',
          starting: 'Starting…',
          waiting: 'Finish in the tab that opened, then come back — this updates itself.',
          openAgain: 'Open again',
          copyLink: 'Copy link',
          failed: 'The authorization did not complete.',
          lostTrack: 'Lost track of the authorization. Try connecting again.',
        },
        profiles: 'Profiles',
        envKeys: 'Environment keys',
        toolCount: 'Tools',
        probeDetail: 'Probe result',
        lastError: 'Last error',
        noEnvKeys: 'No environment keys.',
        none: '-',
        editEnv: 'Edit environment',
      },
      install: {
        heading: 'Add MCP server',
        modeLabel: 'Install mode',
        mode: {
          custom: 'Custom (stdio)',
          remote: 'Remote (HTTP)',
        },
        urlLabel: 'Server URL',
        urlHint:
          'A hosted MCP server. If it authorizes each person separately, connect it from its detail pane after installing.',
        urlInvalid: 'Must be an https URL (http is allowed only for localhost).',
        nameLabel: 'Server name',
        commandLabel: 'Command',
        commandHint:
          'A resolver launch (uvx, npx) is installed once into its own environment and then run by path, so a mount never re-resolves it. If the executable is not named after the package — or the server lives in a git repository — name both: uvx --from <spec> <executable>.',
        argsLabel: 'Arguments',
        addArg: 'Add argument',
        argAria: 'Argument {{index}}',
        runtimeLabel: 'Runs in',
        runtime: { local: 'Aura host', box: "Each identity's box" },
        runtimeHint: {
          local: 'A child process of Aura, prepared once on the host.',
          box: "Started in the calling identity's sandbox box, one process per identity, and verified in yours. Declare a pinned command that fetches itself (npx -y <pkg>@<version>, uvx <pkg>==<version>): each identity gets its own copy. It takes no secrets.",
        },
        initTimeoutLabel: 'First-start timeout (seconds)',
        initTimeoutHint:
          "The first start in an identity's box fetches the package. Empty means 30; at most 600.",
        initTimeoutInvalid: 'A whole number of seconds from 1 to 600.',
        cliLabel: 'CLI equivalent',
        willWriteTo: 'Will write to:',
        duplicateName: 'A server named "{{name}}" already exists. Choose a different name.',
        failed: 'The install was refused and the server gave no reason. Check the runtime logs.',
        preparing: 'Installing the package and verifying the handshake — this can take a minute.',
        submit: 'Install server',
        discard: 'Discard install',
      },
      env: {
        editHeading: 'Environment',
        addKey: 'Add variable',
        addKeyLabel: 'New variable name',
        removeKey: 'Remove {{key}}',
        save: 'Save changes',
        discard: 'Discard changes',
        secretHint: 'Stored secret — leave unchanged to keep it; type a new value to replace it.',
        storedHint: 'Stored value — leave empty to keep it; type a new value to replace it.',
        secretPreserved: 'Unchanged secrets were preserved.',
        state: {
          required: 'Required',
          optional: 'Optional',
          missing: 'Missing',
          placeholder: 'Placeholder',
        },
        softWarning: {
          heading: 'Required values still missing',
          body: "These required variables are still empty or placeholders. You can save now — the server stays blocked until they're set:",
        },
      },
      remote: {
        headersHeading: 'HTTP headers',
        headerName: 'Header name',
        addHeader: 'Add header',
        headerInvalid:
          'A header name is an HTTP field name: letters, digits and "-", with no space, colon or underscore.',
        headerDuplicate: 'This header is already set.',
        bearerHeading: 'Token (Bearer)',
        oauthHeading: 'Advanced: OAuth',
        notSent: 'not sent',
        ignored:
          '{{key}} is never sent to a remote server. Delete it, and set the credential as an HTTP header or a Bearer token.',
      },
      lifecycle: {
        enabled: 'Enabled',
        disabled: 'Disabled',
        enable: 'Enable server',
        disable: 'Disable server',
        remove: 'Remove server',
        removeTitle: 'Remove "{{name}}"?',
        removeBody:
          "This deletes the server from your managed config and unmounts its tools. This can't be undone. An audit entry is recorded.",
        removeConfirm: 'Remove server',
        removeFailed: 'The server could not be removed. Try again or check the runtime logs.',
        toggleFailed: 'The server state could not be changed. Try again or check the runtime logs.',
        removeCancel: 'Keep server',
        deniedTool: 'Excluded — destructive/denied tool (not mounted).',
        probeWarning: "This server didn't respond — shown for this row only.",
        toolsHeading: 'Tools',
      },
    },
    skills: skillsEn,
    plugins: pluginsEn,
    scheduler: schedulerEn,
  },
} as const;

export const governanceIt = {
  signIn: signInIt,
  governance: {
    title: 'Governance',
    readOnlyBanner:
      'Sola lettura — solo visualizzazione. Le modifiche arriveranno in una fase successiva.',
    loading: 'Caricamento…',
    retry: 'Riprova',
    closeAria: 'Chiudi',
    resizeList: 'Ridimensiona la colonna elenco',
    detailEmpty: 'Seleziona una riga per i dettagli',
    error:
      'Impossibile caricare questa scheda. Il servizio potrebbe non essere disponibile. Riprova, o controlla lo stato del runtime.',
    authExpired: 'La tua sessione è scaduta. Accedi di nuovo per continuare.',
    pagination: {
      more: 'Mostra altro',
      status: 'Mostrate {{shown}} di {{total}}',
    },
    rail: {
      label: 'Sezioni governance',
    },
    sections: {
      mcp: 'Server MCP',
      skills: 'Competenze',
      plugins: 'Plugin',
      scheduler: 'Pianificazione',
      audit: 'Audit',
    },
    mcp: {
      emptyHeading: 'Nessun server MCP configurato',
      emptyBody:
        'Ancora nessun server MCP. Aggiungine uno con Aggiungi server MCP — scegli una ricetta o un comando personalizzato.',
      addServer: 'Aggiungi server MCP',
      status: {
        checking: 'Verifica…',
        healthy: 'Integro · {{count}} strumenti',
        timedOut: 'Tempo scaduto — il server non ha risposto',
        error: 'Errore — {{state}}',
      },
      redacted: 'nascosto',
      connect: {
        heading: 'Collega dispositivo',
        checking: 'Verifica stato collegamento…',
        offline: 'Bridge WhatsApp offline — avvia il servizio aura-whatsapp.',
        connected: 'Collegato',
        unlink: 'Scollega',
        unlinkError: 'Impossibile scollegare. Riprova.',
        scanInstructions:
          'Sul telefono apri WhatsApp → Impostazioni → Dispositivi collegati → Collega un dispositivo, poi inquadra questo codice.',
        qrAlt: 'Codice QR per collegare WhatsApp',
        qrExpiryNote:
          'Un codice di abbinamento dura circa un minuto. Se la scansione non fa nulla, chiedine uno nuovo.',
        newCode: 'Nuovo codice',
        newCodeError: 'Impossibile avviare un nuovo abbinamento. Riprova.',
      },
      detail: {
        source: 'Origine',
        riskPolicy: 'Policy rischio',
        profiles: 'Profili',
        none: '-',
        trust: 'Affidabilità',
        runtime: 'Runtime',
        startup: 'Avvio',
        authStatus: 'Stato autenticazione',
        authorization: {
          title: 'La tua autorizzazione',
          authorized: 'Autorizzato per la tua identità',
          expired: 'Accesso scaduto: autorizza di nuovo',
          notAuthorized:
            'Questo server autorizza ogni persona separatamente. Collegalo per autorizzarlo a tuo nome.',
          unsupported: 'Questo server non prevede un flusso di autorizzazione.',
          connect: 'Collega',
          ownBrowser: 'Usa il tuo browser',
          pasteHint: 'Quando la pagina non si carica, copia qui il suo indirizzo',
          returnAddress: 'Indirizzo di ritorno',
          completeSignIn: "Completa l'accesso",
          reconnect: 'Riautorizza',
          disconnect: 'Scollega',
          starting: 'Avvio…',
          waiting: 'Completa nella scheda che si è aperta, poi torna qui — si aggiorna da solo.',
          openAgain: 'Riapri',
          copyLink: 'Copia link',
          failed: "L'autorizzazione non è andata a buon fine.",
          lostTrack: "Ho perso traccia dell'autorizzazione. Riprova a collegarlo.",
        },
        envKeys: 'Chiavi ambiente',
        toolCount: 'Strumenti',
        probeDetail: 'Esito verifica',
        lastError: 'Ultimo errore',
        noEnvKeys: 'Nessuna chiave ambiente.',
        editEnv: 'Modifica ambiente',
      },
      install: {
        heading: 'Aggiungi server MCP',
        modeLabel: 'Modalità installazione',
        mode: {
          custom: 'Personalizzato (stdio)',
          remote: 'Remoto (HTTP)',
        },
        urlLabel: 'URL del server',
        urlHint:
          'Un server MCP ospitato. Se autorizza ogni persona separatamente, collegalo dal suo pannello di dettaglio dopo averlo installato.',
        urlInvalid: 'Deve essere un URL https (http è ammesso solo per localhost).',
        nameLabel: 'Nome server',
        commandLabel: 'Comando',
        commandHint:
          "Un avvio tramite resolver (uvx, npx) viene installato una volta sola nel proprio ambiente e poi eseguito per percorso, così nessun mount lo risolve di nuovo. Se l'eseguibile non ha il nome del pacchetto — o il server sta in un repository git — indicali entrambi: uvx --from <spec> <eseguibile>.",
        argsLabel: 'Argomenti',
        addArg: 'Aggiungi argomento',
        argAria: 'Argomento {{index}}',
        runtimeLabel: 'Gira su',
        runtime: { local: 'Host di Aura', box: 'Box di ogni identità' },
        runtimeHint: {
          local: "Un processo figlio di Aura, preparato una volta sull'host.",
          box: "Avviato nel box sandbox dell'identità che lo chiama, un processo per identità, e verificato nel tuo. Dichiara un comando fissato a una versione che si scarica da sé (npx -y <pkg>@<versione>, uvx <pkg>==<versione>): ogni identità ne ha la propria copia. Non accetta segreti.",
        },
        initTimeoutLabel: 'Timeout del primo avvio (secondi)',
        initTimeoutHint:
          "Il primo avvio nel box di un'identità scarica il pacchetto. Vuoto vale 30; al massimo 600.",
        initTimeoutInvalid: 'Un numero intero di secondi da 1 a 600.',
        cliLabel: 'Equivalente CLI',
        willWriteTo: 'Verrà scritto su:',
        duplicateName: 'Esiste già un server chiamato "{{name}}". Scegli un nome diverso.',
        failed: "L'installazione è stata rifiutata senza un motivo. Controlla i log del runtime.",
        preparing:
          "Installazione del pacchetto e verifica dell'handshake — può richiedere un minuto.",
        submit: 'Installa server',
        discard: 'Annulla installazione',
      },
      env: {
        editHeading: 'Ambiente',
        addKey: 'Aggiungi variabile',
        addKeyLabel: 'Nome della nuova variabile',
        removeKey: 'Rimuovi {{key}}',
        save: 'Salva modifiche',
        discard: 'Annulla modifiche',
        secretHint:
          'Segreto memorizzato — lascia invariato per conservarlo; digita un nuovo valore per sostituirlo.',
        storedHint:
          'Valore memorizzato — lascia vuoto per conservarlo; digita un nuovo valore per sostituirlo.',
        secretPreserved: 'I segreti non modificati sono stati preservati.',
        state: {
          required: 'Obbligatoria',
          optional: 'Opzionale',
          missing: 'Mancante',
          placeholder: 'Segnaposto',
        },
        softWarning: {
          heading: 'Valori obbligatori ancora mancanti',
          body: 'Queste variabili obbligatorie sono ancora vuote o segnaposto. Puoi salvare ora — il server resta bloccato finché non le imposti:',
        },
      },
      remote: {
        headersHeading: 'Header HTTP',
        headerName: "Nome dell'header",
        addHeader: 'Aggiungi header',
        headerInvalid:
          'Il nome di un header è un nome di campo HTTP: lettere, cifre e "-", senza spazi, due punti o trattini bassi.',
        headerDuplicate: "Questo header c'è già.",
        bearerHeading: 'Token (Bearer)',
        oauthHeading: 'Avanzate: OAuth',
        notSent: 'non inviata',
        ignored:
          '{{key}} non viene mai inviata a un server remoto. Eliminala e imposta la credenziale come header HTTP o token Bearer.',
      },
      lifecycle: {
        enabled: 'Abilitato',
        disabled: 'Disabilitato',
        enable: 'Abilita server',
        disable: 'Disabilita server',
        remove: 'Rimuovi server',
        removeTitle: 'Rimuovere "{{name}}"?',
        removeBody:
          'Questo elimina il server dalla configurazione gestita e smonta i suoi strumenti. Non è reversibile. Viene registrata una voce di audit.',
        removeConfirm: 'Rimuovi server',
        removeFailed: 'Impossibile rimuovere il server. Riprova o controlla i log del runtime.',
        toggleFailed:
          'Impossibile cambiare lo stato del server. Riprova o controlla i log del runtime.',
        removeCancel: 'Mantieni server',
        deniedTool: 'Escluso — strumento distruttivo/negato (non montato).',
        probeWarning: 'Questo server non ha risposto — mostrato solo per questa riga.',
        toolsHeading: 'Strumenti',
      },
    },
    skills: skillsIt,
    plugins: pluginsIt,
    scheduler: schedulerIt,
  },
} as const;
