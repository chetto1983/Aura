import { describe, expect, it } from 'vitest';
import { absoluteMediaLinks, withFileLinked, freshestMediaLink } from './crmMedia';
import { mailEditorDrops } from '@/components/mailHtml';

const UUID = '9f1c2d3e-4a5b-4c6d-8e7f-0a1b2c3d4e5f';
const SIGNED = `/api/crm/media/${UUID}?expires=1765400000&amp;signature=${'a'.repeat(64)}`;

describe('absoluteMediaLinks', () => {
  it("makes the daemon's file links absolute, so the editor keeps them", () => {
    const html = `<p><a href="${SIGNED}">offerta.pdf</a> e <img data-id="${UUID}" src="${SIGNED}"></p>`;
    expect(mailEditorDrops(`<p><a href="${SIGNED}">offerta.pdf</a></p>`)).toBe(true);
    const absolute = absoluteMediaLinks(html, 'https://aura.lab');
    expect(absolute).toBe(
      `<p><a href="https://aura.lab${SIGNED}">offerta.pdf</a> e <img data-id="${UUID}" src="https://aura.lab${SIGNED}"></p>`,
    );
    expect(mailEditorDrops(`<p><a href="https://aura.lab${SIGNED}">offerta.pdf</a></p>`)).toBe(
      false,
    );
  });

  it('leaves every other link, and a text without files, as it is', () => {
    const html =
      '<p><a href="https://example.com/media/x">x</a> <a href="/api/crm/people">y</a></p>';
    expect(absoluteMediaLinks(html, 'https://aura.lab')).toBe(html);
    expect(absoluteMediaLinks('<p>nessun file</p>', 'https://aura.lab')).toBe('<p>nessun file</p>');
  });
});

describe('withFileLinked', () => {
  it('adds a paragraph that links the file by its name, escaped', () => {
    expect(
      withFileLinked(
        '<p>Offerta</p>',
        { name: 'a<b>.pdf', url: `/api/crm/media/${UUID}?expires=1&signature=s` },
        'https://aura.lab',
      ),
    ).toBe(
      `<p>Offerta</p><p><a href="https://aura.lab/api/crm/media/${UUID}?expires=1&amp;signature=s">a&lt;b&gt;.pdf</a></p>`,
    );
    expect(withFileLinked('', { name: 'a.pdf', url: '/api/crm/media/x' }, 'https://aura.lab')).toBe(
      '<p><a href="https://aura.lab/api/crm/media/x">a.pdf</a></p>',
    );
  });
});

describe('freshestMediaLink', () => {
  const link = new URL('/api/crm/media/f-1?expires=100&signature=aa', 'https://aura.test');

  it("takes its own file's longest-living address, never another file's", () => {
    const read = [
      { body: '<a href="/api/crm/media/f-1?expires=300&amp;signature=cc">x</a>' },
      { url: '/api/crm/media/f-1?expires=200&signature=bb' },
      { url: '/api/crm/media/f-12?expires=900&signature=dd' },
    ];
    expect(freshestMediaLink(link, read)).toBe('/api/crm/media/f-1?expires=300&signature=cc');
  });

  it('keeps its own address when nothing read is newer', () => {
    const read = [undefined, { url: '/api/crm/media/f-1?expires=50&signature=bb' }];
    expect(freshestMediaLink(link, read)).toBe(link.pathname + link.search);
  });
});
