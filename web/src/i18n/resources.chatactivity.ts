import { toolNamesEn, toolNamesIt } from './resources.toolnames';

// The `chat.reasoning.*`, `chat.tool.*`, `chat.work.*` and `chat.toolName.*` bundles, split out of
// resources.ts per the composerEffort precedent to keep that file under the 600-LOC cap. Each
// locale spreads its bundle into `chat`. Add every key to BOTH en AND it: a missing key in either
// language fails the parity gate (D-10).

const chatReasoningEn = {
  thinking: 'Thinking…',
  label: 'Reasoning',
  regionAria: 'Model reasoning',
  pending: 'Thinking...',
};

const chatReasoningIt = {
  thinking: 'Sto ragionando…',
  label: 'Ragionamento',
  regionAria: 'Ragionamento del modello',
  pending: 'Ragionamento in corso...',
};

const chatToolEn = {
  regionAria: '{{tool}} result',
  request: 'Request',
  result: 'Result',
  copy: 'Copy result',
  copied: 'Copied',
  copyAria: 'Copy the raw result',
  meta: {
    results_one: '{{count}} result',
    results_other: '{{count}} results',
    lines_one: '{{count}} line',
    lines_other: '{{count}} lines',
    workers_one: '{{count}} agent',
    workers_other: '{{count}} agents',
    chars_one: '{{count}} char',
    chars_other: '{{count}} chars',
  },
  duration: {
    seconds: '{{value}} s',
    minutes: '{{minutes}} min {{seconds}} s',
  },
  interruptedDetail: 'No result was recorded for this execution.',
  unknownDetail: 'Nothing confirmed how this ended: it may have gone through.',
  status: {
    running: 'Running',
    done: 'Done',
    error: 'Failed',
    refused: 'Refused',
    notRun: 'Not run',
    canceled: 'Canceled',
    interrupted: 'No known result',
  },
};

const chatToolIt = {
  regionAria: 'Risultato di {{tool}}',
  request: 'Richiesta',
  result: 'Risultato',
  copy: 'Copia risultato',
  copied: 'Copiato',
  copyAria: 'Copia il risultato grezzo',
  meta: {
    results_one: '{{count}} risultato',
    results_other: '{{count}} risultati',
    lines_one: '{{count}} riga',
    lines_other: '{{count}} righe',
    workers_one: '{{count}} agente',
    workers_other: '{{count}} agenti',
    chars_one: '{{count}} carattere',
    chars_other: '{{count}} caratteri',
  },
  duration: {
    seconds: '{{value}} s',
    minutes: '{{minutes}} min {{seconds}} s',
  },
  interruptedDetail: 'Non è stato registrato un risultato per questa esecuzione.',
  unknownDetail: 'Niente conferma come è finita: potrebbe essere andata a buon fine.',
  status: {
    running: 'In corso',
    done: 'Completato',
    error: 'Non riuscito',
    refused: 'Rifiutato',
    notRun: 'Non eseguito',
    canceled: 'Annullato',
    interrupted: 'Senza esito',
  },
};

const chatWorkEn = {
  running: 'Working',
  waiting: 'Paused',
  waitingYou: 'waiting for you',
  done: 'Worked for {{duration}}',
  steps_one: '{{count}} step',
  steps_other: '{{count}} steps',
  failed_one: '{{count}} failed',
  failed_other: '{{count}} failed',
  unknown: '{{count}} with no known result',
  refused_one: '{{count}} refused',
  refused_other: '{{count}} refused',
  notRun_one: '{{count}} not run',
  notRun_other: '{{count}} not run',
};

const chatWorkIt: typeof chatWorkEn = {
  running: 'Sto lavorando',
  waiting: 'Mi sono fermata',
  waitingYou: 'aspetto te',
  done: 'Ho lavorato {{duration}}',
  steps_one: '{{count}} passo',
  steps_other: '{{count}} passi',
  failed_one: '{{count}} non riuscito',
  failed_other: '{{count}} non riusciti',
  unknown: '{{count}} senza esito',
  refused_one: '{{count}} rifiutato',
  refused_other: '{{count}} rifiutati',
  notRun_one: '{{count}} non eseguito',
  notRun_other: '{{count}} non eseguiti',
};

export const chatActivityEn = {
  reasoning: chatReasoningEn,
  tool: chatToolEn,
  work: chatWorkEn,
  toolName: toolNamesEn,
};

export const chatActivityIt = {
  reasoning: chatReasoningIt,
  tool: chatToolIt,
  work: chatWorkIt,
  toolName: toolNamesIt,
};
