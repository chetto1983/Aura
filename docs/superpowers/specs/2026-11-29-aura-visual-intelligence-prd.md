# PRD — AURA VISUAL INTELLIGENCE V1.0

> Data originale: 2026-11-29; revisione: 2026-11-30. Stato: roadmap di prodotto, non specifica esecutiva approvata.
> La PR ora include inventario e un esperimento offline su una sola immagine; non implementa il sistema completo.
> Inventario: [evidenze](../verification/2026-11-30-visual-intelligence-inventory.md). Perimetro corrente: [design sperimentale](2026-11-30-single-image-semantic-validation-design.md). Verifica runtime e Reel reali restano pendenti.
> Riferimento repository alla preparazione: `1a79089234e9f624cb010f6d3b2d448a2fa383ac`.
> Metodo Andrea consultato: `Andy-PMS/metodo-andrea@90097b8656bff84e3bf1781cf102a9eac425f466`.
> Il documento registra la richiesta di prodotto; non modifica il registro delle misure in `prd.md`.

## 1. Obiettivo

Realizzare un nuovo strumento nativo e riutilizzabile di Aura dedicato alla comprensione semantica delle immagini, dei video, dell’audio e alla verifica qualitativa dei contenuti multimediali.

Lo strumento deve essere accessibile agli agenti attraverso l’infrastruttura MCP esistente.

Non deve essere limitato al workflow privato Social Studio. I paragrafi seguenti conservano gli obiettivi futuri; ciascun componente richiede inventario, baseline e specifica separati prima della realizzazione.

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

Estendere l’indicizzazione multimediale già presente in `services/ingest/media.py` e Documenti, senza un secondo indicizzatore. Riutilizzare Garage, memoria nativa e memoizzazione CocoIndex. Le lacune da verificare separatamente sono segmenti video ricercabili per azione/timecode, provenienza/versione delle verifiche e storico degli utilizzi. Conservare il default video metadata-only che protegge STT. Riferimenti: `2026-10-25-media-vision-primary-design.md`, `2026-09-19-studio-media-editing-design.md`, `2026-11-28-vision-large-photo-resize-design.md`.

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

Confine: questi nomi appartengono alle skill private osservate su Aura, non a componenti nativi del repository pubblico. Sono ruoli editoriali; non si attesta che siano sette worker autonomi. Eventuali integrazioni future potranno servire:

- Research & Trends.
- Image Hunter.
- Video Hunter.
- Media Librarian.
- Creative Director.
- Quality Reviewer.
- Social Performance Analyst.

Skill osservate: `social-reel-creator-local` (titolo V5.2), `social-reel-editorial-v6` (V6.1), `social-reel-visual-intelligence-v61` (V6.1). Compatibilità futura da collaudare, non già implementata.

Human Voice Workflow e Platform Intelligence sono policy private, non API native. Preservare la voce originale e valutare archivio/ricerca nei confini autorizzati; nessuna promessa di apprendimento permanente nel nucleo pubblico.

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

Appliance di riferimento: 16 GB per l’intero stack. Inference multimodale remota tramite provider già autorizzato, incluso OpenRouter, è ammessa; non richiede un nuovo VLM residente. Misurare memoria locale, decode, CPU, latenza e costi. Macchine da 64–128 GB sono opzionali e non implicano prestazioni già dimostrate.

## 12. Test di regressione obbligatori

I Reel 03 e 04 sono collaudi privati sul lab VM: non pubblicare file o dati del progetto. Registrare esiti depurati in `docs/superpowers/verification/`. Per la CI occorrono fixture sintetiche o con licenza; le forme geometriche dello spike coprono soltanto il contratto iniziale, non tutti i casi A–H. Nessuno di questi collaudi reali è dichiarato superato.

- **Test A:** respingere un Reel dedicato a una fiera del tartufo composto soltanto da immagini della città.
- **Test B:** respingere una scena di risotto utilizzata per rappresentare la preparazione dei tajarin.
- **Test C:** verificare la corrispondenza tra termini gastronomici pronunciati e sceneggiatura.
- **Test D:** impedire a un modello esclusivamente testuale di dichiarare completata una verifica visiva.
- **Test E:** recuperare una scena video attraverso la descrizione dell’azione rappresentata.
- **Test F:** verificare che un asset già analizzato non venga inutilmente rielaborato.
- **Test G:** verificare l’isolamento tra utenti.
- **Test H:** verificare il corretto salvataggio nella sezione Documenti.

## 13. Roadmap futura (non piano esecutivo della PR)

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
