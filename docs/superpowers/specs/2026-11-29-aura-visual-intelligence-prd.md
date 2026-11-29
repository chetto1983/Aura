# PRD — AURA VISUAL INTELLIGENCE V1.0

> Data: 2026-11-29. Stato: proposta di requisiti, da analizzare e implementare.
> Questa PR è esclusivamente documentale: non attesta capacità runtime, implementazioni o test eseguiti.
> L'analisi preliminare, la verifica del modello configurato e il collaudo sui Reel reali restano attività da svolgere con le autorizzazioni necessarie.
> Riferimento repository alla preparazione: `1a79089234e9f624cb010f6d3b2d448a2fa383ac`.
> Metodo Andrea consultato: `Andy-PMS/metodo-andrea@90097b8656bff84e3bf1781cf102a9eac425f466`.
> Il documento registra la richiesta di prodotto; non modifica il registro delle misure in `prd.md`.

## 1. Obiettivo

Realizzare un nuovo strumento nativo e riutilizzabile di Aura dedicato alla comprensione semantica delle immagini, dei video, dell’audio e alla verifica qualitativa dei contenuti multimediali.

Lo strumento deve essere accessibile agli agenti attraverso l’infrastruttura MCP esistente.

Non deve essere limitato al progetto Social Studio.

## 2. Analisi preliminare del repository

Analizzare prioritariamente:

- `internal/assets/turn_media_loader.go`
- `internal/llm/content_projection.go`
- `services/ingest/media.py`
- `docs/document-ingestion.md`
- `docs/CAPABILITIES.md`
- `internal/skills/embed/filmcraft-aura/SKILL.md`

Individuare le funzionalità già implementate e riutilizzarle.

Verificare il modello attualmente configurato, le capacità multimodali, i percorsi di fallback testuale, gli strumenti MCP disponibili e le autorizzazioni.

Non duplicare infrastrutture esistenti.

## 3. Image Analyzer

Implementare una funzione per analizzare direttamente il contenuto delle fotografie.

Restituire informazioni strutturate relative a:

- Soggetti.
- Oggetti.
- Persone e animali.
- Azioni.
- Ambientazioni.
- Elementi distintivi.
- Qualità fotografica.
- Composizione.
- Potenziale narrativo.
- Livello di affidabilità.
- Eventuali elementi non identificabili.

Non dedurre automaticamente la località, la data o l’autenticità di un evento dalla sola immagine.

## 4. Video Analyzer

Implementare l’analisi dei video attraverso:

- Rilevamento dei cambi di scena.
- Estrazione di fotogrammi rappresentativi.
- Analisi di più fotogrammi per comprendere le azioni.
- Identificazione di soggetti e oggetti.
- Descrizione delle sequenze.
- Timecode iniziali e finali.
- Valutazione della qualità tecnica.
- Individuazione delle sequenze utilizzabili.

Riutilizzare FilmCraft e, se necessario, FFmpeg locale.

Non analizzare indiscriminatamente ogni singolo fotogramma.

Utilizzare campionamento adattivo per contenere RAM, CPU, token e tempi di elaborazione.

## 5. Audio Analyzer

Riutilizzare Whisper locale per:

- Trascrivere la voce originale.
- Identificare le frasi e i relativi timecode.
- Verificare la corrispondenza con la sceneggiatura.
- Individuare possibili errori terminologici.
- Segnalare parole incerte.
- Verificare la sincronizzazione dei sottotitoli.

Non modificare la voce originale senza autorizzazione.

## 6. Media Indexer

Integrare l’indicizzazione multimediale con la sezione Documenti nativa di Aura.

Utilizzare Garage per i file originali e i servizi nativi di memoria e indicizzazione per le informazioni derivate.

Registrare:

- Identificativo univoco dell’asset.
- Hash del contenuto.
- Descrizione semantica.
- Soggetti e azioni.
- Timecode.
- Progetto di appartenenza.
- Provenienza.
- Licenza.
- Storico degli utilizzi.
- Versione dell’analisi.
- Modello utilizzato.

Consentire la ricerca trasversale tra progetti autorizzati.

Non duplicare inutilmente i file.

Non ripetere l’analisi di un asset già indicizzato, salvo modifiche o necessità di aggiornamento.

## 7. Semantic Validator

Implementare una funzione che riceva:

- Frase della sceneggiatura.
- Obiettivo della scena.
- Elementi visivi obbligatori.
- Elementi facoltativi.
- Asset da verificare.
- Contesto delle scene precedenti e successive.

Restituire uno dei seguenti esiti:

- **PASS**: scena coerente.
- **FAIL**: scena incoerente.
- **UNVERIFIED**: verifica non eseguibile o insufficiente.

Fornire motivazioni, elementi mancanti, contraddizioni e suggerimenti di correzione.

Un punteggio estetico elevato non può compensare un’incoerenza semantica significativa.

Riutilizzare, quando applicabile, il meccanismo Mandatory di `content_projection.go`.

Non consentire fallback testuali silenziosi quando è obbligatoria la verifica visiva.

## 8. Final Quality Gate

Analizzare il file multimediale effettivamente esportato.

Verificare:

- Coerenza tra voce, sottotitoli e immagini.
- Presenza dei soggetti principali.
- Continuità narrativa.
- Correttezza delle azioni.
- Leggibilità.
- Ritmo.
- Qualità tecnica.
- Sincronizzazione.
- Ripetitività.
- Adeguatezza alla piattaforma social.

Una criticità semantica significativa deve impedire l’approvazione definitiva.

Attivare un ciclo di correzione e nuova verifica.

Limitare i tentativi automatici per evitare cicli infiniti.

Se non è possibile completare la verifica, conservare il progetto e indicare chiaramente che il risultato non è ancora approvato.

## 9. Integrazione con Social Studio

Rendere lo strumento disponibile agli agenti esistenti:

- Research & Trends.
- Image Hunter.
- Video Hunter.
- Media Librarian.
- Creative Director.
- Quality Reviewer.
- Social Performance Analyst.

Integrare la compatibilità con Social Reel Creator V6.1 e successive.

Mantenere Human Voice Workflow, Platform Intelligence, archivio trasversale, ricerca continua e apprendimento permanente.

## 10. Gestione dei modelli

Separare le attività testuali dalle attività visive.

Utilizzare modelli locali quando adeguati.

Utilizzare un modello multimodale autorizzato per le verifiche visive.

Non presumere le capacità di un modello dal suo nome: verificarle attraverso test effettivi.

Non attivare servizi esterni a pagamento senza autorizzazione.

## 11. Ottimizzazione delle risorse

Utilizzare code di elaborazione e concorrenza configurabile.

Condividere i modelli tra gli agenti.

Memorizzare le analisi attraverso hash e cache persistente.

Fornire agli agenti soltanto il contesto necessario.

Evitare di saturare Whisper o il servizio di indicizzazione documentale.

Mantenere compatibilità con server da 64 GB di RAM, espandibili a 128 GB.

## 12. Test di regressione obbligatori

Utilizzare i Reel 03 e 04 del progetto Tartufo d’Asti.

- **Test A:** respingere un Reel dedicato a una fiera del tartufo composto soltanto da immagini della città.
- **Test B:** respingere una scena di risotto utilizzata per rappresentare la preparazione dei tajarin.
- **Test C:** verificare la corrispondenza tra termini gastronomici pronunciati e sceneggiatura.
- **Test D:** impedire a un modello esclusivamente testuale di dichiarare completata una verifica visiva.
- **Test E:** recuperare una scena video attraverso la descrizione dell’azione rappresentata.
- **Test F:** verificare che un asset già analizzato non venga inutilmente rielaborato.
- **Test G:** verificare l’isolamento tra utenti.
- **Test H:** verificare il corretto salvataggio nella sezione Documenti.

## 13. Modalità di sviluppo

1. Prima fase: analisi del repository e diagnosi delle capacità esistenti.
2. Seconda fase: implementazione del nucleo di analisi visiva.
3. Terza fase: indicizzazione semantica incrementale.
4. Quarta fase: Semantic Validator e Final Quality Gate.
5. Quinta fase: integrazione con gli agenti e la skill.
6. Sesta fase: collaudo con i due Reel reali.

Non alterare le funzionalità esistenti senza necessità.

Non effettuare modifiche distruttive.

Documentare i file modificati, i test eseguiti, i risultati ottenuti e i limiti residui.

Considerare completato lo sviluppo soltanto dopo aver dimostrato che gli errori presenti nei due Reel vengono effettivamente rilevati.
