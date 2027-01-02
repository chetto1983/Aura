import{n}from"./rolldown-runtime-EGe-iR-J.js";var t,e;function r(){return(r=n((()=>{t={web_search:`Web search`,web_fetch:`Page read`,document_search:`Document search`,document_open:`Document read`,read_file:`File read`,write_file:`File write`,patch:`File edit`,search_files:`File search`,send_file:`File delivery`,shell_exec:`Command`,shell_poll:`Command check`,shell_kill:`Command stop`,tool_search:`Tool search`,tool_poll:`Job check`,read_tool_output:`Result read`,skill:`Skill`,skill_manage:`Skill management`,plugin_pack:`Plugin`,mcp_server:`MCP server`,task:`Scheduled task`,todo_write:`To-do list`,board:`Board`,mail_follow:`Reply follow-up`,swarm_spawn:`Agents started`,swarm_control:`Change to a background job`,swarm_status:`Agents status`,image_generate:`Image creation`,video_generate:`Video creation`,voice_generate:`Voice recording`,current_time:`Date and time`,ask_user:`Question for you`},e={web_search:`Ricerca sul web`,web_fetch:`Lettura di una pagina`,document_search:`Ricerca nei documenti`,document_open:`Lettura di un documento`,read_file:`Lettura di un file`,write_file:`Scrittura di un file`,patch:`Modifica di un file`,search_files:`Ricerca nei file`,send_file:`Consegna di un file`,shell_exec:`Comando`,shell_poll:`Controllo di un comando`,shell_kill:`Arresto di un comando`,tool_search:`Ricerca di strumenti`,tool_poll:`Controllo di un lavoro`,read_tool_output:`Lettura di un risultato`,skill:`Competenza`,skill_manage:`Gestione delle competenze`,plugin_pack:`Plugin`,mcp_server:`Server MCP`,task:`Attività pianificata`,todo_write:`Lista di cose da fare`,board:`Bacheca`,mail_follow:`Attesa di una risposta`,swarm_spawn:`Avvio di agenti`,swarm_control:`Modifica a un lavoro in corso`,swarm_status:`Stato degli agenti`,image_generate:`Creazione di un'immagine`,video_generate:`Creazione di un video`,voice_generate:`Registrazione della voce`,current_time:`Data e ora`,ask_user:`Domanda per te`}})))()}var i,a;function o(){return(o=n((()=>{i={approval:{frame:{approval:`Approval required`,input:`Input required`,shell:`Shell command`,destructive:`Destructive action`},group:{title:`{{count}} requests to approve`,progress:`{{done}} of {{total}}`,approved:`Approved`,declined:`Declined`,gone:`No longer waiting`,cancelled:`Cancelled`},lock:`Answer the request above to continue.`,question:{none:`(none)`,gateway:`Approve {{tool}} (risk={{risk}})?
This mutating action is WITHHELD until you accept.`,args:`args`,omitted_one:`… {{count}} more character not shown: the card has a length limit.`,omitted_other:`… {{count}} more characters not shown: the card has a length limit.`,omittedArgs_one:`… {{count}} more argument not shown: the card has a length limit.`,omittedArgs_other:`… {{count}} more arguments not shown: the card has a length limit.`,target:`target: {{target}}`,shell:`Approve the shell_exec command?
directory: {{cwd}}
command:
{{command}}
sha256: {{digest}}`,shellEnv:`environment variables: {{env}}`,shellBackground:`in the background: yes`,shellTimeout:`timeout_ms: {{timeout}}`,shellScope:`Approving covers this command text in this directory, and whatever that text points to when it runs.`,shellFields:{cwd:`directory`,command:`command`,env:`environment variables`,background:`in the background`,yes:`yes`,timeout:`timeout_ms`},once:`once`,plugin:{install:`Approve plugin install?
plugin: {{plugin}}
source: {{source}}
skills {{skills}}
connectors {{connectors}}
skipped {{skipped}}
mcp: {{mcp}}
notes {{notes}}
sha256: {{digest}}`,remove:`Approve plugin removal?
plugin: {{plugin}}
source: {{source}}
skills {{skills}}
connectors {{connectors}}
plugin data: {{data}}
sha256: {{digest}}`,none:`none`,mcpEnabled:`enabled`,mcpDisabled:`disabled — {{reason}}`,dataKept:`kept`,dataDeleted:`deleted in your box`},mcp:{remove:`Approve MCP server removal?
server: {{server}}
runs: {{runs}}
credentials deleted: {{credentials}}
sha256: {{digest}}`,noCredentials:`none`},task:{cancel:`Approve cancelling a task not scheduled in this chat?
task: {{task}}
kind: {{kind}}
schedule: {{schedule}}
next run: {{next}}
payload: {{payload}}
sha256: {{digest}}`,noNextRun:`none`},scheduledConsent:{card:`Approve this scheduled agent_job and the destructive tools its runs may use?
goal: {{goal}}
schedule: {{schedule}}
first run: {{when}}
tools:
{{tools}}
sha256: {{digest}}`,recipients:`recipients`,noDestructive:`Its runs use no destructive action.`,title:`Scheduled task`,goal:`Goal`,schedule:`Cadence`,everyMinutes_one:`Every minute`,everyMinutes_other:`Every {{count}} minutes`,when:`First run`,tools:`Destructive tools its runs may use`}},scope:{once:`Approve once`,session:`Approve {{subject}} for this conversation`,always:`Always approve {{subject}}, tasks included`,more:`Other durations`},message:{title:`Message to send`,kinds:{new:`Message to send`,reply:`Reply to send`,forward:`Message to forward`,invitation:`Invitation to send`,invitation_update:`Updated invitation to send`,invitation_answer:`Answer to an invitation`},fields:{from:`From`,to:`To`,recipient:`To`,recipients:`To`,cc:`Cc`,bcc:`Bcc`,subject:`Subject`,original_subject:`Original email`,draft:`Draft`,body:`Text`,html_body:`Text`,message:`Text`,text:`Text`,attachments:`Attachments`,without_attachments:`Without attachments`,reply_all:`Reply to all`,no_quote:`Without the original text`,send_at:`When`,summary:`Title`,description:`Description`,guests:`Guests`,location:`Place`,event:`Event`,calendar:`Calendar`,account:`Account`,start:`Start`,end:`End`,all_day:`All day`,series:`Every date`,response:`Answer`,from_name:`Sender name`,draft_only:`Draft only`,time_zone:`Time zone`,private:`Private`,show_as:`Show as`,reminder_minutes:`Reminder, minutes before`,no_reminder:`No reminder`,repeat:`Repeats`,through:`Sent through`},values:{true:`yes`,false:`no`,accepted:`accepted`,tentative:`maybe`,declined:`declined`},session:`Always send in this chat, to anyone`,always:`Always send, tasks included, to anyone`,send:`Send`,decline:`Don't send`,held:`Approved · leaves once you answer the others`,notSent:`Not sent`},files:{label:`File`,labelOf:`File ({{place}})`,picture:`Preview of {{name}}`},edit:{open:`Edit`,save:`Save`,cancel:`Cancel`,edited:`Edited`,empty:`This field cannot be empty.`,tooLong:`The text is too long. Shorten it and try again.`,loadError:`The full text could not be read. Try again.`,refused:`Your changes were not accepted and nothing was sent. Correct the text and try again.`},card:{freeText:`Your answer`,freeTextPlaceholder:`Type your answer`,answer:`Answer`,decline:`Decline`,cancel:`Cancel run`,declined:`Declined.`,answered:`Answered.`,cancelled:`Run cancelled.`,confirmCancel:`Stop this run?`,confirmCancelYes:`Stop run`,confirmCancelNo:`Keep running`,error:`Couldn't resume this run. It may have already been answered or cancelled.`,busy:`Conversation busy: try again in a moment.`},terminal:{expired:`Expired — auto-resolved.`}}},a={approval:{frame:{approval:`Approvazione richiesta`,input:`Input richiesto`,shell:`Comando nella shell`,destructive:`Azione distruttiva`},group:{title:`{{count}} richieste da approvare`,progress:`{{done}} di {{total}}`,approved:`Approvata`,declined:`Rifiutata`,gone:`Non più in attesa`,cancelled:`Annullata`},lock:`Rispondi alla richiesta qui sopra per continuare.`,question:{none:`(nessuno)`,gateway:`Approva {{tool}} (rischio={{risk}})?
Questa azione mutante resta BLOCCATA finché non accetti.`,args:`argomenti`,omitted_one:`… {{count}} carattere oltre il limite della scheda.`,omitted_other:`… {{count}} caratteri oltre il limite della scheda.`,omittedArgs_one:`… {{count}} argomento oltre il limite della scheda.`,omittedArgs_other:`… {{count}} argomenti oltre il limite della scheda.`,target:`oggetto: {{target}}`,shell:`Approva il comando shell_exec?
directory: {{cwd}}
comando:
{{command}}
sha256: {{digest}}`,shellEnv:`variabili d'ambiente: {{env}}`,shellBackground:`in background: sì`,shellTimeout:`timeout_ms: {{timeout}}`,shellScope:`L'approvazione vale per il testo di questo comando in questa directory, e per ciò a cui quel testo rimanda quando viene eseguito.`,shellFields:{cwd:`cartella`,command:`comando`,env:`variabili d'ambiente`,background:`in background`,yes:`sì`,timeout:`timeout_ms`},once:`una volta`,plugin:{install:`Approva l'installazione del plugin?
plugin: {{plugin}}
origine: {{source}}
competenze {{skills}}
connettori {{connectors}}
saltati {{skipped}}
mcp: {{mcp}}
note {{notes}}
sha256: {{digest}}`,remove:`Approva la rimozione del plugin?
plugin: {{plugin}}
origine: {{source}}
competenze {{skills}}
connettori {{connectors}}
dati del plugin: {{data}}
sha256: {{digest}}`,none:`nessuno`,mcpEnabled:`attivo`,mcpDisabled:`disattivato — {{reason}}`,dataKept:`conservati`,dataDeleted:`eliminati nel tuo box`},mcp:{remove:`Approva la rimozione del server MCP?
server: {{server}}
esegue: {{runs}}
credenziali eliminate: {{credentials}}
sha256: {{digest}}`,noCredentials:`nessuna`},task:{cancel:`Approva l'annullamento di un'attività non pianificata in questa chat?
attività: {{task}}
tipo: {{kind}}
pianificazione: {{schedule}}
prossima esecuzione: {{next}}
contenuto: {{payload}}
sha256: {{digest}}`,noNextRun:`nessuna`},scheduledConsent:{card:`Approva questa attività pianificata e gli strumenti distruttivi che le sue esecuzioni possono usare?
obiettivo: {{goal}}
pianificazione: {{schedule}}
prima esecuzione: {{when}}
strumenti:
{{tools}}
sha256: {{digest}}`,recipients:`destinatari`,noDestructive:`Le sue esecuzioni non usano azioni distruttive.`,title:`Attività pianificata`,goal:`Obiettivo`,schedule:`Cadenza`,everyMinutes_one:`Ogni minuto`,everyMinutes_other:`Ogni {{count}} minuti`,when:`Prima esecuzione`,tools:`Strumenti distruttivi che le sue esecuzioni possono usare`}},scope:{once:`Approva una volta`,session:`Approva {{subject}} per questa conversazione`,always:`Approva sempre, anche nei task: {{subject}}`,more:`Altre durate`},message:{title:`Messaggio da inviare`,kinds:{new:`Messaggio da inviare`,reply:`Risposta da inviare`,forward:`Messaggio da inoltrare`,invitation:`Invito da inviare`,invitation_update:`Invito aggiornato da inviare`,invitation_answer:`Risposta a un invito`},fields:{from:`Da`,to:`A`,recipient:`A`,recipients:`A`,cc:`Cc`,bcc:`Ccn`,subject:`Oggetto`,original_subject:`Mail originale`,draft:`Bozza`,body:`Testo`,html_body:`Testo`,message:`Testo`,text:`Testo`,attachments:`Allegati`,without_attachments:`Senza allegati`,reply_all:`Rispondi a tutti`,no_quote:`Senza il testo originale`,send_at:`Quando`,summary:`Titolo`,description:`Descrizione`,guests:`Invitati`,location:`Luogo`,event:`Evento`,calendar:`Calendario`,account:`Account`,start:`Inizio`,end:`Fine`,all_day:`Tutto il giorno`,series:`Tutte le date`,response:`Risposta`,from_name:`Nome di chi scrive`,draft_only:`Solo bozza`,time_zone:`Fuso orario`,private:`Privato`,show_as:`Mostra come`,reminder_minutes:`Avviso, minuti prima`,no_reminder:`Senza avviso`,repeat:`Si ripete`,through:`Spedito da`},values:{true:`sì`,false:`no`,accepted:`accettato`,tentative:`forse`,declined:`rifiutato`},session:`Invia sempre in questa chat, a chiunque`,always:`Invia sempre, anche nei task, a chiunque`,send:`Invia`,decline:`Non inviare`,held:`Approvata · parte quando rispondi anche alle altre`,notSent:`Non inviata`},files:{label:`File`,labelOf:`File ({{place}})`,picture:`Anteprima di {{name}}`},edit:{open:`Modifica`,save:`Salva`,cancel:`Annulla`,edited:`Modificato`,empty:`Questo campo non può restare vuoto.`,tooLong:`Il testo è troppo lungo. Accorcialo e riprova.`,loadError:`Non riesco a leggere il testo intero. Riprova.`,refused:`Le modifiche non sono state accettate e non è partito niente. Correggi il testo e riprova.`},card:{freeText:`La tua risposta`,freeTextPlaceholder:`Scrivi la tua risposta`,answer:`Rispondi`,decline:`Rifiuta`,cancel:`Annulla esecuzione`,declined:`Rifiutata.`,answered:`Risposta inviata.`,cancelled:`Esecuzione annullata.`,confirmCancel:`Fermare questa esecuzione?`,confirmCancelYes:`Ferma esecuzione`,confirmCancelNo:`Continua`,error:`Impossibile riprendere questa esecuzione. Potrebbe essere già stata gestita o annullata.`,busy:`Conversazione occupata: riprova tra poco.`},terminal:{expired:`Scaduta — risolta automaticamente.`}}}})))()}export{t as a,r as i,a as n,e as o,o as r,i as t};