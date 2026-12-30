# The CRM in Go: the decisions the code cites

Companion of `2026-12-27-crm-go-design.md`. Relaticle 3.17.0's recorded answers are what the Go service gives, except where a line here says otherwise.
R are the decisions on the reads (2026-12-27), W those on the writes (2026-12-28). Comments, the replay's list of accepted differences and the recording's README cite them by number.

## Reads

- **R6, R23.** No internal id reaches a person. Deals on deleted stages are one row, "Fase eliminata"; no stage is `Unspecified`, no company `No Company`.
- **R7.** Sums are exact to the cent, computed in `numeric`.
- **R8.** Pipeline rows with equal counts go by label, then id. Relaticle has no fixed order.
- **R9.** A person's day follows their time zone, then `AURA_CRM_TIMEZONE`, then UTC.
- **R10.** Sorting by a choice follows the order of its options, empty last.
- **R11.** A search in formatted text also finds what HTML stores escaped: `D'Amico`.
- **R12.** Text order is the database's own collation; the recording's sorts by bytes.
- **R13, R16.** Explanations are in our words: refusals in Italian, tool texts in English. That both refuse is compared.
- **R14.** Not copied: conditions on a related record's fields, `fetch`, `list-custom-fields-tool`.
- **R17.** A read that runs out of time (10 s) says to narrow the filter or the search.
- **R19, R20, R21.** The settings routes answer the recorded flags; a timeout there is a 422.
- **R22.** Replaced by W9 and W26.
- **W81.** A record answers every active field of its kind, empty ones as `null` or `[]`, also a field made after the record. Relaticle leaves that one out.
- **W83.** In a schema the example of a choice field is the first of its own labels, `null` when it has none. Relaticle's is always "In progress" or "Enterprise, EU", refused if sent.
- **R24.** The pool has at least 10 connections, whatever the processors.
- **R25.** A search of 1.2 to 2.3 s at 20,000 notes and 50,000 people is accepted.

## Values

- **W6.** A day alone in a date-time field is midnight UTC, and so is a time without an offset.
- **W7.** A date is `YYYY-MM-DD`; a date-time may have `T` or a blank, seconds, a fraction and an offset. Anything else is refused with the form to use.
- **W8.** A name or title is trimmed and never empty.
- **W9, W26.** A phone is read by Google's own rules (`nyaruka/phonenumbers`) and kept as E.164 with `;ext=`. What is not valid as written is tried once without a zero in brackets. Filters read it the same way.
- **W35.** For +39, `(0)` before a valid ten-digit mobile is dropped.
- **W36, W45, W51.** What is not one number is refused: a last `/8`, ` - 12` or `(12)` after a number that is whole without it. One separator throughout is one number; a last group of one digit never is part of it. "int. 12" is an extension.
- **W37.** Characters nobody sees go first.
- **W61.** A number written without its country code is read as Italian, in the service, its filters and the page; a foreign one is written with its own. W35, W36, W45 and W51 hold for it. Eleven digits that are also an Italian number, as a VAT number beginning 0123, are that number. Known and accepted: a foreign number of ten digits that is also a valid Italian one (`32 2 555 12 12`) is read as Italian, and a short landline written with 39 and no `+` (`39 02 422989`) as a mobile number.
- **W18.** A write to an encrypted field is refused; it reads as empty.
- **W19, W40.** Whole numbers are exact, however they are written, or refused.
- **W33, W39.** An amount is kept to the cent as it was asked for, or refused.
- **W15.** Tags are trimmed, empty ones dropped, anything that is not text refused; the value kept is the option's own name.
- **W22.** A yes or no is "Sì" or "No" in the history.
- **W41.** A field Relaticle marks as required is not enforced by a write.

## Formatted text

- **W10.** Kept by `bluemonday`, Markdown read by `goldmark`. Never kept: a script, an event, a `javascript:` or `data:` link, a style. An image inside the text only if it is png, jpeg, gif or webp.
- **W25.** A number or a yes or no sent as a text goes the same way as any text.
- **W27, W28, W38.** What a browser puts on a line of its own ends its line; no two words are glued. A pasted page's title goes.
- **W29.** What is too tangled is refused, never cut in silence.
- **W42, W55.** At most 200 KB, sent and stored. A longer one of Relaticle's is read whole, and stays when it is sent back as it is.
- **W43.** Never stored at more than ten times what was sent, once past 100 KB.
- **W44, W50.** A text over 8 KB waits its turn, so the memory is that of one text whatever arrives together.
- **W47.** It is converted before the transaction begins.

## Records, links, history

- **W3.** Owners and assignees are members of the workspace.
- **W13.** Members are listed by name, then id.
- **W11.** A list past its limit is refused only if it is longer than what is stored.
- **W62.** The form's phone has the country beside it: the one the number says, else the last chosen on that device, else the browser's, else Italy.
- **W70.** A phone and a link field hold up to 5 values, as emails and domains do, whatever their setting says: Relaticle gives one, and a person at work has an office number and a mobile. The setting in the row is not rewritten. A list already longer stays (W11).
- **W14.** An empty reference is no reference; on update it clears the company or the owner.
- **W16.** A link to a deleted record can be detached.
- **W17.** An argument nobody declared is refused.
- **W20.** Emails and domains are unique without letter case, among live records. An old pair stays.
- **W31, W34.** A field marked unique is unique whatever its type, but for a yes or no and a formatted text.
- **W32.** The same address twice in one list is kept once, the first as written.
- **W5, W23.** A refusal lists every wrong field at once, and a duplicate says whose the value is, by name.
- **W21.** No history line for the references given at creation.
- **W24.** Links removed together are written by the linked records' names; the matches of a 409, the oldest first.
- **W46.** Detaching somebody who is no member does nothing. An update's list with a link to a deleted record is refused. A delete's answer is in English, for the model.
- **W56.** A formatted text in the history keeps its words apart where a tag parts them.
- **W57.** A plain text in the history is shown as it was written, tags and all: the page escapes it.

## Import and locks

- **W12.** The matched value is always kept.
- **W52.** `account_owner_id` in a row is refused; with `merge` an empty list removes nothing; at most 200 locked values a write and 1,000 values a list.
- **W53.** One order for every write: the values it brings, then the row.

## Settings: fields and stages

- **W63.** A refusal is in Italian, names the field or the option by its label, and says "la lista è cambiata, ricarica" instead of chat words.
- **W64.** A field whose name has no Latin letter or digit gets the code `campo`, `campo_1`, …, where Relaticle leaves it empty.
- **W65.** `replacements: {id: ""}` empties the field on the records of the removed option, as Relaticle. The page never sends it, and the history keeps the old value.
- **W66.** An option held only by deleted records goes without asking; their value is emptied with a history line, as Relaticle.
- **W67.** Options of an encrypted field are refused (W18).
- **W68.** Every write of values takes a shared lock on the fields of its kind: two statements more, so no deal stays on a stage that is gone.
- **W69.** Two administrators at once on one list: names and options are protected, the order is the last one saved, since the request carries no old order.

## Files

- **W59.** A save never writes to the bucket: the rows of `media` are claimed in the record's own transaction.
- **W60, W74.** A file no text links any more goes back to pending, and its 24 hours start from then (`created_at`, which the cleaning reads).
- **W71.** A file is ours by its row and its owner, never by the address in the text: any host with `/media/<uuid>` is read, as Relaticle does, and written back with our address.
- **W72.** A pending file belongs to who uploaded it: a colleague neither claims it nor finishes its upload.
- **W73.** A released file remembers its record (`released_by`): a colleague who undoes puts it back there and nowhere else; who uploaded it may also link it in another record.
- **W75.** A file has its row from `create-upload-url`: nothing is in the bucket without a row, and a row may have no object.
- **W76.** Content that is refused is answered 204 to the PUT and refused in words by `upload-file`, as Relaticle; it is never stored.
- **W77.** `upload-file` asked twice for one upload answers the same file.
- **W78.** A name ends as an accepted type in both tools; the type is the content's.
- **W79.** `GET /media/{uuid}` without a good signature is 403 whether the file exists or not. An empty PUT is 422.
- **W80.** Relaticle's limit of 60 uploads an hour is not there.
- **W82.** A text saved more than 24 hours after its upload keeps a link to a file that is gone, as Relaticle; on one saved from the cockpit, the tap says the file is not there any more.
- **W84.** Deleting a field of formatted text leaves its files attached to their records, unread and not cleaned. Nobody can make such a field from the cockpit; if that changes, the delete releases them.

## The card of a delete

- **W48.** A record that cannot be read raises no card and is not deleted. One with no name says "senza nome".
- **W49, W54.** The card says the name and when the record was added, to the second, in the reader's time zone, and never an id.

## Aura's memory and the CRM

- **W85.** The phone, email, role and company of a customer's, supplier's or partner's person go in the CRM and are read there: it wins over the memory. One sentence of the
  system prompt says it, because the sentence that orders to store at once stands there. The price is one call for a contact's phone the memory already has.
- **W86.** The operator's private contacts (family, friends, a doctor, a lawyer) stay in the memory, whatever employer is named. When unsure, the CRM is searched; what it
  does not know stays in the memory.
- **W87.** A phone or a role changed in the CRM is forgotten in the memory, not superseded: superseding writes the new value there too.

## The cutover

- **W88.** The copy taken before it is `crm-before-go.dump`: the nightly cleaning removes every `aura_crm-*.dump` after 14 days.
- **W89.** One copy, of the whole database, and none at the drop of the tables: nothing is written between the two. It goes once the new CRM answers and the counts hold; the
  nightly dumps of `aura_crm` made by Relaticle stay their 14 days.
- **W90.** The Go service starts on no database that still has Relaticle's tables until the updater has written `AURA_CRM_COPIED`. A restart of the machine in the day of the
  update stops Posta and WhatsApp for about three minutes, and after a failed cutover the CRM waits for the night or an administrator's request.
- **W91.** An administrator's "Aggiorna subito" within three hours of a failure uses the copy already taken: the live data has not been touched since.
