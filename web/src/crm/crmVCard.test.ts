import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { CRMRecord } from './crmApi';
import { downloadVCard, personVCard } from './crmVCard';
import { downloadBlob } from '@/lib/download';

vi.mock('@/lib/download', () => ({ downloadBlob: vi.fn() }));

// A person as Relaticle 3.15.1 reads it: list fields carry their values as labels.
const NICCOLO: CRMRecord = {
  id: 'p-1',
  attributes: {
    name: 'Niccolò De Ferraris',
    created_at: '2026-12-06T08:00:00.000000Z',
    updated_at: '2026-12-06T08:00:00.000000Z',
    custom_fields: {
      job_title: 'Responsabile acquisti, Nord-Est',
      emails: [
        { id: 'e1', label: 'n.ferraris@ferraris-om.it' },
        { id: 'e2', label: 'niccolo@example.it' },
      ],
      phone_number: [
        { id: 't1', label: '+390115550145' },
        { id: 't2', label: '+393331234567' },
      ],
      linkedin: [
        {
          id: 'https://www.linkedin.com/in/niccolo-ferraris',
          label: 'https://www.linkedin.com/in/niccolo-ferraris',
        },
      ],
    },
  },
  company: { id: 'c-1', name: 'Officine Ferraris; S.r.l.' },
};

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(new Date('2026-12-10T21:10:39Z'));
});

afterEach(() => {
  vi.useRealTimers();
});

describe('personVCard', () => {
  it('writes the name, company, title, every email and phone, and LinkedIn', () => {
    expect(personVCard(NICCOLO)).toBe(
      [
        'BEGIN:VCARD',
        'VERSION:3.0',
        'PRODID:-//vcard-creator//vcard-creator 1.1.0//EN',
        'REV:2026-12-10T21:10:39Z',
        'FN:Niccolò De Ferraris',
        'N:De Ferraris;Niccolò;;;',
        'ORG:Officine Ferraris\\; S.r.l.',
        'TITLE:Responsabile acquisti\\, Nord-Est',
        'EMAIL:n.ferraris@ferraris-om.it',
        'EMAIL:niccolo@example.it',
        'TEL:+390115550145',
        'TEL:+393331234567',
        'URL:https://www.linkedin.com/in/niccolo-ferraris',
        'END:VCARD',
        '',
      ].join('\r\n'),
    );
  });

  it('writes a person with only a name', () => {
    const bare: CRMRecord = {
      ...NICCOLO,
      company: null,
      attributes: { ...NICCOLO.attributes, name: ' Cher ', custom_fields: {} },
    };
    expect(personVCard(bare)).toBe(
      [
        'BEGIN:VCARD',
        'VERSION:3.0',
        'PRODID:-//vcard-creator//vcard-creator 1.1.0//EN',
        'REV:2026-12-10T21:10:39Z',
        'FN:Cher',
        'N:;Cher;;;',
        'END:VCARD',
        '',
      ].join('\r\n'),
    );
  });
});

describe('downloadVCard', () => {
  it('saves the card as <name>.vcf, a name a file system takes', () => {
    downloadVCard({ ...NICCOLO, attributes: { ...NICCOLO.attributes, name: 'Ada A/B' } });
    const [blob, name] = vi.mocked(downloadBlob).mock.calls[0] ?? [];
    expect(name).toBe('Ada A B.vcf');
    expect(blob?.type).toBe('text/vcard;charset=utf-8');
  });
});
