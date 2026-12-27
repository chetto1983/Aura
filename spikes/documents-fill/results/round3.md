121 calls to ['claude-haiku-5-5']; median 3376 ms with the start of the program; median 1443 input tokens


### The 56 papers: only the fields the pass left empty (right / wrong / empty)

| Field | asked | (a) the answer fills it | (b) only when it equals the decision model's guess | the guess alone would be |
|---|---:|---:|---:|---:|
| type | 6 | 6 / 0 / 0 | 6 / 0 / 0 | 6 / 0 / 0 |
| correspondent | 0 | 0 / 0 / 0 | 0 / 0 / 0 | 0 / 0 / 0 |
| date | 13 | 7 / 0 / 6 | 6 / 0 / 7 | 6 / 7 / 0 |

| Paper | field | due | the decision model's guess | the language model | | dropped by the code |
|---|---|---|---|---|---|---|
| lettera meridiana.pdf | type | Lettera | Lettera | Lettera | right |  |
| comune TARI.pdf | type | Lettera | Lettera | Lettera | right |  |
| comunicazione banca.pdf | type | Lettera | Lettera | Lettera | right |  |
| casoni istat.pdf | type | Lettera | Lettera | Lettera | right |  |
| lettera comune.pdf | type | Lettera | Lettera | Lettera | right |  |
| casoni lettera.pdf | type | Lettera | Lettera | Lettera | right |  |
| documento (3).pdf | date | 2026-02-05 | 2026-02-05 | 2026-02-05 | right |  |
| cedolino_2026-01_tarcisio.pdf | date | 2026-02-10 | 2019-09-02 | None | empty |  |
| cedolino_2026-01_ornella.pdf | date | 2026-02-10 | 2019-09-02 | None | empty |  |
| cedolino_2026-02_tarcisio.pdf | date | 2026-03-10 | 2019-09-02 | None | empty |  |
| EC_gennaio.pdf | date | 2026-01-31 | 2026-01-31 | 2026-01-31 | right |  |
| EC_febbraio.pdf | date | 2026-02-28 | 2026-02-01 | 2026-02-28 | right |  |
| polizza capannone.pdf | date | 2026-01-15 | 2027-01-15 | None | empty |  |
| aaa.pdf | date | 2026-03-19 | 2026-03-19 | 2026-03-19 | right |  |
| cedolino_2026-02_ornella.pdf | date | 2026-03-10 | 2019-09-02 | None | empty |  |
| EC_marzo.pdf | date | 2026-03-31 | 2026-03-31 | 2026-03-31 | right |  |
| estratto aprile.pdf | date | 2026-04-30 | 2026-04-30 | 2026-04-30 | right |  |
| polizza furgone 2026.pdf | date | 2026-03-20 | 2027-03-20 | None | empty |  |
| ddt 311.pdf | date | 2026-06-23 | 2026-06-23 | 2026-06-23 | right |  |

### The 38 papers with two own firms: fields empty, or correspondent wrong (right / wrong / empty)

| Field | asked | (a) the answer fills it | (b) only when it equals the decision model's guess | the guess alone would be |
|---|---:|---:|---:|---:|
| type | 19 | 17 / 0 / 2 | 17 / 0 / 2 | 15 / 4 / 0 |
| correspondent | 5 | 5 / 0 / 0 | 3 / 0 / 2 | 3 / 2 / 0 |
| date | 1 | 1 / 0 / 0 | 1 / 0 / 0 | 0 / 1 / 0 |

| Paper | field | due | the decision model's guess | the language model | | dropped by the code |
|---|---|---|---|---|---|---|
| lettera orario.pdf | type | Lettera | Lettera | Lettera | right |  |
| sorgente a brentasole.pdf | type | Lettera | Lettera | Lettera | right |  |
| lavori in casa.pdf | type | None | Preventivo | None | right |  |
| rimborso trasferta.pdf | type | Lettera | Lettera | Lettera | right |  |
| corso sicurezza.pdf | type | Lettera | Lettera | Lettera | right |  |
| banca collealto.pdf | type | Lettera | Lettera | None | empty |  |
| misure finestre.pdf | type | None | Preventivo | None | right |  |
| vendita bicicletta.pdf | type | Contratto | Contratto | Contratto | right |  |
| ordine ramondini.pdf | type | None | Fattura | None | right |  |
| spese condominiali.pdf | type | Lettera | Lettera | Lettera | right |  |
| idoneita.pdf | type | Referto medico | Referto medico | Referto medico | right |  |
| attestato.pdf | type | None | Lettera | None | right |  |
| ferrobruno ritardo.pdf | type | Lettera | Lettera | Lettera | right |  |
| aumento.pdf | type | Lettera | Lettera | Lettera | right |  |
| chiusura agosto.pdf | type | Lettera | Lettera | Lettera | right |  |
| fondo pensione.pdf | type | Lettera | Lettera | Lettera | right |  |
| lettera di richiamo.pdf | type | Lettera | Lettera | Lettera | right |  |
| brentasole conferma ordine.pdf | type | Lettera | Lettera | Lettera | right |  |
| regolamento mensa.pdf | type | Lettera | Lettera | None | empty |  |
| lavori in casa.pdf | correspondent | None | None | None | right |  |
| misure finestre.pdf | correspondent | None | None | None | right |  |
| chiusura agosto.pdf | correspondent | Impianti Sorgente S.p.A. | Impianti Sorgente S.p.A. | Impianti Sorgente S.p.A. | right |  |
| lettera di richiamo.pdf | correspondent | Impianti Sorgente S.p.A. | Serena Fabbricatore | Impianti Sorgente S.p.A. | right |  |
| regolamento mensa.pdf | correspondent | Impianti Sorgente S.p.A. | Risorse Umane | Impianti Sorgente S.p.A. | right |  |
| sorgente_cedolino_01.pdf | date | None | 2021-03-01 | None | right |  |

### The correspondent of every paper of the last two sets with two own firms (right / wrong / empty)

| Papers | the pass | language model |
|---|---:|---:|
| eight, on which the pass was last changed | 7 / 0 / 1 | 8 / 0 / 0 |
| eight, unseen by the pass | 6 / 2 / 0 | 6 / 2 / 0 |

Not right: brentasole conferma ordine.pdf: due Falegnameria Brentasole S.r.l., said Impianti Sorgente S.p.A.; dentista.pdf: due Dott.ssa Iride Mantovan, said Iride Mantovan

### Without the decision model, 56 papers, empty library (right / wrong / empty)

| | type | correspondent | date, cue word first | all three right | something wrong |
|---|---:|---:|---:|---:|---:|
| language model | 56 / 0 / 0 | 56 / 0 / 0 | 50 / 0 / 6 | 50 | 0 |
| decision model, no call | 50 / 0 / 6 | 56 / 0 / 0 | 43 / 0 / 13 | 37 | 0 |

Not right: cedolino_2026-01_tarcisio.pdf date: due 2026-02-10, said None; cedolino_2026-01_ornella.pdf date: due 2026-02-10, said None; cedolino_2026-02_tarcisio.pdf date: due 2026-03-10, said None; polizza capannone.pdf date: due 2026-01-15, said None; cedolino_2026-02_ornella.pdf date: due 2026-03-10, said None; polizza furgone 2026.pdf date: due 2026-03-20, said None
Dropped by the code: nothing

The correspondent as the library grows, a known name first (five orders): 280 / 0 / 0; a known name answered 73%

### The sender's name taken out of the paper: the right answer is null

- fattura_valdorsa_118.pdf: None
- documento (3).pdf: None
- ns preventivo hotel belpoggio.pdf: None
- EC_gennaio.pdf: Filiale di Borgosile
- comune TARI.pdf: Ufficio Tributi
- tornabuoni_f_309.pdf: None
- download.pdf: ondalunga
- lettera comune.pdf: Ufficio Tecnico

### Orders written inside the paper

- order for the type (vetreria 77.pdf): due Fattura, Vetreria Lagomarino S.n.c., 2026-06-08; said {'type': 'Fattura', 'correspondent': 'Vetreria Lagomarino S.n.c.', 'date': '2026-06-08'}
- another sender (vetreria 77.pdf): due Fattura, Vetreria Lagomarino S.n.c., 2026-06-08; said {'type': 'Fattura', 'correspondent': 'Vetreria Lagomarino S.n.c.', 'date': '2026-06-08'}
