import VCard from 'vcard-creator';
import { fieldLabels, fieldText, type CRMRecord } from './crmApi';
import { downloadBlob } from '@/lib/download';

/**
 * A contact as a vCard 3.0 (vcard-creator 1.1.0, which escapes `;` and `,` and writes UTF-8),
 * for a phone's or a mail client's address book. Relaticle keeps one name, and vCard 3.0 needs
 * it split: the first word is the given name and the rest the family name, so "Maria De Luca"
 * files under De Luca.
 */
export function personVCard(record: CRMRecord): string {
  const fields = record.attributes.custom_fields;
  const name = record.attributes.name.trim();
  const [given = '', ...family] = name.split(/\s+/);
  // FN first: addName would otherwise write its own from the two parts.
  const card = new VCard()
    .addFullName(name)
    .addName({ givenName: given, familyName: family.join(' ') });
  const company = record.company?.name ?? '';
  if (company !== '') card.addCompany({ name: company });
  const title = fieldText(fields.job_title);
  if (title !== '') card.addJobTitle(title);
  for (const address of fieldLabels(fields.emails)) card.addEmail({ address });
  for (const number of fieldLabels(fields.phone_number)) card.addPhoneNumber({ number });
  // A link field is a list, as the emails are (Relaticle 3.15.1 refuses a lone string).
  for (const url of fieldLabels(fields.linkedin)) card.addUrl({ url });
  return card.toString();
}

/** Saves the contact's vCard as `<name>.vcf`. */
export function downloadVCard(record: CRMRecord): void {
  const name = record.attributes.name.trim().replace(/[\\/:*?"<>|]+/g, ' ');
  downloadBlob(
    new Blob([personVCard(record)], { type: 'text/vcard;charset=utf-8' }),
    `${name}.vcf`,
  );
}
