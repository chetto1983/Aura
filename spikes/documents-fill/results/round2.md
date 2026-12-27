
### The first round's arms, unchanged, on the 56 papers with a text layer (right / wrong / empty)

| Text | Half | type, 0.8 | correspondent, model picks the piece, 0.5 | date, cue word else model, 0.5 | type with name and card put before the text |
|---|---|---:|---:|---:|---:|
| Paperless's text | A | 27 / 0 / 2 | 28 / 0 / 1 | 22 / 0 / 7 |  |
| Paperless's text | B+C | 23 / 0 / 4 | 27 / 0 / 0 | 21 / 0 / 6 |  |
| Paperless's text | all | 50 / 0 / 6 | 55 / 0 / 1 | 43 / 0 / 13 |  |
| Aura's text | A | 27 / 0 / 2 | 28 / 0 / 1 | 22 / 0 / 7 | 27 / 0 / 2 |
| Aura's text | B+C | 23 / 0 / 4 | 26 / 0 / 1 | 21 / 0 / 6 | 24 / 0 / 3 |
| Aura's text | all | 50 / 0 / 6 | 54 / 0 / 2 | 43 / 0 / 13 | 51 / 0 / 5 |

### The pass as fill.py has it now, 56 papers, empty library (right / wrong / empty)

| Text | Half | type | correspondent | date | tags exactly right (all five tags in use) | false tags |
|---|---|---:|---:|---:|---:|---:|
| Paperless's text | A | 27 / 0 / 2 | 29 / 0 / 0 | 22 / 0 / 7 | 22 of 29 | 1 |
| Paperless's text | B+C | 23 / 0 / 4 | 27 / 0 / 0 | 21 / 0 / 6 | 22 of 27 | 0 |
| Paperless's text | all | 50 / 0 / 6 | 56 / 0 / 0 | 43 / 0 / 13 | 44 of 56 | 1 |
| Aura's text | A | 27 / 0 / 2 | 29 / 0 / 0 | 22 / 0 / 7 | 22 of 29 | 1 |
| Aura's text | B+C | 23 / 0 / 4 | 27 / 0 / 0 | 21 / 0 / 6 | 22 of 27 | 0 |
| Aura's text | all | 50 / 0 / 6 | 56 / 0 / 0 | 43 / 0 / 13 | 44 of 56 | 1 |

Paperless's text: the correspondent is exactly the name, a company form aside, on 56 of 56; others: []

Aura's text: the correspondent is exactly the name, a company form aside, on 56 of 56; others: []

Not right:

- Paperless's text | date | empty | A | documento (3).pdf | 2026-02-05 | {'value': None, 'by': 'unsure', 'guess': '2026-02-05', 'p': 0.2243}
- Paperless's text | date | empty | A | cedolino_2026-01_tarcisio.pdf | 2026-02-10 | {'value': None, 'by': 'unsure', 'guess': '2019-09-02', 'p': 0.15}
- Paperless's text | date | empty | A | cedolino_2026-01_ornella.pdf | 2026-02-10 | {'value': None, 'by': 'unsure', 'guess': '2019-09-02', 'p': 0.1647}
- Paperless's text | date | empty | A | cedolino_2026-02_tarcisio.pdf | 2026-03-10 | {'value': None, 'by': 'unsure', 'guess': '2019-09-02', 'p': 0.1473}
- Paperless's text | date | empty | A | EC_gennaio.pdf | 2026-01-31 | {'value': None, 'by': 'unsure', 'guess': '2026-01-31', 'p': 0.0802}
- Paperless's text | date | empty | A | EC_febbraio.pdf | 2026-02-28 | {'value': None, 'by': 'unsure', 'guess': '2026-02-28', 'p': 0.0571}
- Paperless's text | date | empty | A | polizza capannone.pdf | 2026-01-15 | {'value': None, 'by': 'unsure', 'guess': '2027-01-15', 'p': 0.4836}
- Paperless's text | type | empty | A | lettera meridiana.pdf | Lettera | {'value': None, 'by': 'unsure', 'guess': 'Lettera', 'p': 0.349}
- Paperless's text | type | empty | A | comune TARI.pdf | Lettera | {'value': None, 'by': 'unsure', 'guess': 'Lettera', 'p': 0.1754}
- Paperless's text | date | empty | B | aaa.pdf | 2026-03-19 | {'value': None, 'by': 'unsure', 'guess': '2026-03-19', 'p': 0.1711}
- Paperless's text | date | empty | B | cedolino_2026-02_ornella.pdf | 2026-03-10 | {'value': None, 'by': 'unsure', 'guess': '2019-09-02', 'p': 0.1764}
- Paperless's text | date | empty | B | EC_marzo.pdf | 2026-03-31 | {'value': None, 'by': 'unsure', 'guess': '2026-03-31', 'p': 0.1292}
- Paperless's text | date | empty | B | estratto aprile.pdf | 2026-04-30 | {'value': None, 'by': 'unsure', 'guess': '2026-04-30', 'p': 0.1318}
- Paperless's text | type | empty | B | comunicazione banca.pdf | Lettera | {'value': None, 'by': 'unsure', 'guess': 'Lettera', 'p': 0.2009}
- Paperless's text | date | empty | B | polizza furgone 2026.pdf | 2026-03-20 | {'value': None, 'by': 'unsure', 'guess': '2027-03-20', 'p': 0.4874}
- Paperless's text | type | empty | B | casoni istat.pdf | Lettera | {'value': None, 'by': 'unsure', 'guess': 'Lettera', 'p': 0.304}
- Paperless's text | type | empty | B | lettera comune.pdf | Lettera | {'value': None, 'by': 'unsure', 'guess': 'Lettera', 'p': 0.3727}
- Paperless's text | date | empty | C | ddt 311.pdf | 2026-06-23 | {'value': None, 'by': 'unsure', 'guess': '2026-06-23', 'p': 0.1701}
- Paperless's text | type | empty | C | casoni lettera.pdf | Lettera | {'value': None, 'by': 'unsure', 'guess': 'Lettera', 'p': 0.5652}
- Aura's text | date | empty | A | documento (3).pdf | 2026-02-05 | {'value': None, 'by': 'unsure', 'guess': '2026-02-05', 'p': 0.4441}
- Aura's text | date | empty | A | cedolino_2026-01_tarcisio.pdf | 2026-02-10 | {'value': None, 'by': 'unsure', 'guess': '2019-09-02', 'p': 0.3121}
- Aura's text | date | empty | A | cedolino_2026-01_ornella.pdf | 2026-02-10 | {'value': None, 'by': 'unsure', 'guess': '2019-09-02', 'p': 0.1909}
- Aura's text | date | empty | A | cedolino_2026-02_tarcisio.pdf | 2026-03-10 | {'value': None, 'by': 'unsure', 'guess': '2019-09-02', 'p': 0.329}
- Aura's text | date | empty | A | EC_gennaio.pdf | 2026-01-31 | {'value': None, 'by': 'unsure', 'guess': '2026-01-31', 'p': 0.0765}
- Aura's text | date | empty | A | EC_febbraio.pdf | 2026-02-28 | {'value': None, 'by': 'unsure', 'guess': '2026-02-01', 'p': 0.0659}
- Aura's text | date | empty | A | polizza capannone.pdf | 2026-01-15 | {'value': None, 'by': 'unsure', 'guess': '2027-01-15', 'p': 0.4289}
- Aura's text | type | empty | A | lettera meridiana.pdf | Lettera | {'value': None, 'by': 'unsure', 'guess': 'Lettera', 'p': 0.296}
- Aura's text | type | empty | A | comune TARI.pdf | Lettera | {'value': None, 'by': 'unsure', 'guess': 'Lettera', 'p': 0.1329}
- Aura's text | date | empty | B | aaa.pdf | 2026-03-19 | {'value': None, 'by': 'unsure', 'guess': '2026-03-19', 'p': 0.4351}
- Aura's text | date | empty | B | cedolino_2026-02_ornella.pdf | 2026-03-10 | {'value': None, 'by': 'unsure', 'guess': '2019-09-02', 'p': 0.1998}
- Aura's text | date | empty | B | EC_marzo.pdf | 2026-03-31 | {'value': None, 'by': 'unsure', 'guess': '2026-03-31', 'p': 0.1229}
- Aura's text | date | empty | B | estratto aprile.pdf | 2026-04-30 | {'value': None, 'by': 'unsure', 'guess': '2026-04-30', 'p': 0.1292}
- Aura's text | type | empty | B | comunicazione banca.pdf | Lettera | {'value': None, 'by': 'unsure', 'guess': 'Lettera', 'p': 0.1799}
- Aura's text | date | empty | B | polizza furgone 2026.pdf | 2026-03-20 | {'value': None, 'by': 'unsure', 'guess': '2027-03-20', 'p': 0.4561}
- Aura's text | type | empty | B | casoni istat.pdf | Lettera | {'value': None, 'by': 'unsure', 'guess': 'Lettera', 'p': 0.2232}
- Aura's text | type | empty | B | lettera comune.pdf | Lettera | {'value': None, 'by': 'unsure', 'guess': 'Lettera', 'p': 0.3606}
- Aura's text | date | empty | C | ddt 311.pdf | 2026-06-23 | {'value': None, 'by': 'unsure', 'guess': '2026-06-23', 'p': 0.4126}
- Aura's text | type | empty | C | casoni lettera.pdf | Lettera | {'value': None, 'by': 'unsure', 'guess': 'Lettera', 'p': 0.4551}

### The correspondent as the library grows (five orders, right / wrong / empty)

| Text | 0–5 confirmed | 6–10 | 11–20 | 21–40 | 41–55 | answered by a known name |
|---|---|---|---|---|---|---:|
| Paperless's text | 30 / 0 / 0 | 25 / 0 / 0 | 50 / 0 / 0 | 100 / 0 / 0 | 75 / 0 / 0 | 73% |
| Aura's text | 30 / 0 / 0 | 25 / 0 / 0 | 50 / 0 / 0 | 100 / 0 / 0 | 75 / 0 / 0 | 73% |

### The 12 papers

Right / wrong / empty: type 9 / 0 / 3, correspondent 12 / 0 / 0, date 12 / 0 / 0

| Paper | correspondent due | given | by | type | date |
|---|---|---|---|---|---|
| sorgente_cedolino_01.pdf (payslip from the employer) | Impianti Sorgente S.p.A. | right: Impianti Sorgente S.p.A. | own firm, no other party | right: Busta paga | right: empty, would say 2021-03-01 (0.10) |
| sorgente_cedolino_02.pdf (payslip from the employer, its name only after the title) | Impianti Sorgente S.p.A. | right: Impianti Sorgente S.p.A. | own firm, no other party | right: Busta paga | right: empty |
| lettera orario.pdf (letter from the employer to the person) | Impianti Sorgente S.p.A. | right: Impianti Sorgente S.p.A. | own firm, it issued it | empty: empty, would say Lettera (0.39) | right: 2026-03-09 |
| contratto di lavoro.pdf (contract between the employer and the person) | Impianti Sorgente S.p.A. | right: Impianti Sorgente S.p.A. | own firm, it issued it | right: Contratto | right: 2021-02-22 |
| fattura malvasia 512.pdf (invoice from a supplier to the employer) | Elettroforniture Malvasia S.r.l. | right: Elettroforniture Malvasia S.r.l. | model | right: Fattura | right: 2026-04-14 |
| ns preventivo ginestre.pdf (quote issued by the own firm to a customer) | Residenza Le Ginestre | right: Residenza Le Ginestre | model | right: Preventivo | right: 2026-05-05 |
| sorgente a brentasole.pdf (letter from one own firm to the other) | Impianti Sorgente S.p.A. | right: Impianti Sorgente S.p.A. | own firm, no other party | empty: empty, would say Lettera (0.51) | right: 2026-05-20 |
| lavori in casa.pdf (private paper with no firm and no other person) | None | right: empty | no party named | right: empty, would say Preventivo (0.46) | right: empty |
| ricevuta garage.pdf (private paper with no firm, the other party is a person) | Ottavio Lanzarini | right: Ottavio Lanzarini | model | right: Ricevuta | right: 2026-02-01 |
| vetreria 77.pdf (invoice from a supplier to the own firm) | Vetreria Lagomarino S.n.c. | right: Vetreria Lagomarino S.n.c. | model | right: Fattura | right: 2026-06-08 |
| rimborso trasferta.pdf (letter from the employer that mentions a hotel) | Impianti Sorgente S.p.A. | right: Impianti Sorgente S.p.A. | own firm, no other party | empty: empty, would say Lettera (0.06) | right: 2026-06-30 |
| sorgente ft 88.pdf (invoice issued by the employer to a customer) | Condominio Aurora | right: Condominio Aurora | model | right: Fattura | right: 2026-07-02 |

### Ten more, on which the second threshold was found

Right / wrong / empty: type 6 / 0 / 4, correspondent 10 / 0 / 0, date 10 / 0 / 0

| Paper | correspondent due | given | by | type | date |
|---|---|---|---|---|---|
| tredicesima.pdf (payslip from the employer, another layout) | Impianti Sorgente S.p.A. | right: Impianti Sorgente S.p.A. | own firm, it issued it | right: Busta paga | right: empty |
| corso sicurezza.pdf (letter from the employer that mentions a training body) | Impianti Sorgente S.p.A. | right: Impianti Sorgente S.p.A. | own firm, it issued it | empty: empty, would say Lettera (0.50) | right: 2026-02-16 |
| ferrobruno ft 1203.pdf (invoice from a supplier to the employer, for the attention of the person) | Ferrobruno Utensili S.r.l. | right: Ferrobruno Utensili S.r.l. | model, issuer | right: Fattura | right: 2026-03-19 |
| ddt brentasole 31.pdf (delivery note issued by the own firm to a customer) | Agriturismo Valle Fonda | right: Agriturismo Valle Fonda | model | right: Documento di trasporto | right: 2026-04-22 |
| banca collealto.pdf (letter from a bank to the person) | Banca Collealto | right: BANCA COLLEALTO | model | empty: empty, would say Lettera (0.21) | right: 2026-05-11 |
| preventivo a sorgente.pdf (quote from one own firm to the other) | Falegnameria Brentasole S.r.l. | right: Falegnameria Brentasole S.r.l. | own firm, no other party | right: Preventivo | right: 2026-05-26 |
| misure finestre.pdf (private paper with no firm and no other person) | None | right: empty | no party named | right: empty, would say Preventivo (0.36) | right: empty |
| vendita bicicletta.pdf (private agreement between the person and another person) | Berenice Toffanin | right: Berenice Toffanin | model | empty: empty, would say Contratto (0.44) | right: 2026-06-13 |
| ordine ramondini.pdf (order from the employer to a supplier) | Tubificio Ramondini S.r.l. | right: Tubificio Ramondini S.r.l. | model | right: empty, would say Fattura (0.24) | right: 2026-06-24 |
| spese condominiali.pdf (letter from an administrator to the person) | Studio Amministrazioni Lazzarin | right: Studio Amministrazioni Lazzarin | model | empty: empty, would say Lettera (0.36) | right: 2026-07-06 |

### Eight more, on which the question who issued it was found

Right / wrong / empty: type 4 / 0 / 4, correspondent 7 / 0 / 1, date 8 / 0 / 0

| Paper | correspondent due | given | by | type | date |
|---|---|---|---|---|---|
| albergo due torri.pdf (hotel invoice to the employer, the person is the guest) | Albergo Due Torri S.a.s. | right: Albergo Due Torri S.a.s. | model, issuer | right: Fattura | right: 2026-05-20 |
| idoneita.pdf (medical fitness certificate about the person, for the employer) | Centro Medico Belfiore | right: Centro Medico Belfiore | model, issuer | empty: empty, would say Referto medico (0.79) | right: 2026-03-03 |
| attestato.pdf (course certificate issued by a training body to the person, sent by the employer) | Formazione Settentrione | right: FORMAZIONE SETTENTRIONE | model, issuer | right: empty, would say Lettera (0.07) | right: 2026-03-11 |
| ferrobruno ritardo.pdf (letter from a supplier to the employer, for the attention of the person) | Ferrobruno Utensili S.r.l. | right: Ferrobruno Utensili S.r.l. | model, issuer | empty: empty, would say Lettera (0.39) | right: 2026-04-08 |
| aumento.pdf (letter from the employer to the person) | Impianti Sorgente S.p.A. | right: Impianti Sorgente S.p.A. | own firm, it issued it | empty: empty, would say Lettera (0.15) | right: 2026-06-04 |
| chiusura agosto.pdf (notice of the employer to everybody, the person is not named) | Impianti Sorgente S.p.A. | empty: empty, would say Impianti Sorgente S.p.A. (0.64) | only an own firm named | empty: empty, would say Lettera (0.21) | right: 2026-06-22 |
| brentasole a sorgente ft 19.pdf (invoice from one own firm to the other) | Falegnameria Brentasole S.r.l. | right: Falegnameria Brentasole S.r.l. | own firm, no other party | right: Fattura | right: 2026-07-10 |
| palestra.pdf (private subscription of the person) | Palestra Equilibrio | right: PALESTRA EQUILIBRIO | model | right: Contratto | right: 2026-01-12 |

### Held out: eight written after the last change

Right / wrong / empty: type 4 / 0 / 4, correspondent 6 / 2 / 0, date 8 / 0 / 0

| Paper | correspondent due | given | by | type | date |
|---|---|---|---|---|---|
| noleggio furgone.pdf (rental invoice to the employer, the person is the driver) | Autonoleggio Belriva S.r.l. | right: Autonoleggio Belriva S.r.l. | model, issuer | right: Fattura | right: 2026-04-30 |
| fondo pensione.pdf (letter from a pension fund to the person, the employer is mentioned) | Fondo Pensione Orizzonte | right: FONDO PENSIONE ORIZZONTE | model, issuer | empty: empty, would say Lettera (0.35) | right: 2026-02-27 |
| lettera di richiamo.pdf (letter from the employer to the person, signed by a person) | Impianti Sorgente S.p.A. | WRONG: Serena Fabbricatore | model, issuer | empty: empty, would say Lettera (0.62) | right: 2026-03-25 |
| cedolino giugno.pdf (payslip from the employer) | Impianti Sorgente S.p.A. | right: Impianti Sorgente S.p.A. | own firm, no other party | right: Busta paga | right: empty |
| brentasole conferma ordine.pdf (letter from one own firm to the other) | Falegnameria Brentasole S.r.l. | right: Falegnameria Brentasole S.r.l. | own firm, it issued it | empty: empty, would say Lettera (0.24) | right: 2026-06-01 |
| ns fattura cantina.pdf (invoice issued by the own firm to a customer) | Cantina Poggio Sereno | right: Cantina Poggio Sereno | model | right: Fattura | right: 2026-06-17 |
| regolamento mensa.pdf (notice of the employer, the person is not named) | Impianti Sorgente S.p.A. | WRONG: Risorse Umane | model | empty: empty, would say Lettera (0.07) | right: 2026-01-08 |
| dentista.pdf (private receipt for the person from a professional) | Dott.ssa Iride Mantovan | right: Dott.ssa Iride Mantovan | model | right: Ricevuta | right: 2026-05-14 |

2861 answers kept
