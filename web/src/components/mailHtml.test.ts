import { describe, expect, it } from 'vitest';
import { htmlWithImagesNamed, mailEditorDrops } from './mailHtml';

describe('htmlWithImagesNamed', () => {
  it('writes an image as its alt, else its file, in its place', () => {
    expect(htmlWithImagesNamed('<p>logo: <img alt="logo.png" src="/m/1/x.png?sig=1"> ok</p>')).toBe(
      '<p>logo: 🖼 logo.png ok</p>',
    );
    expect(
      htmlWithImagesNamed('<p><img data-id="f-1" src="/media/f-1/report.png?signature=x"></p>'),
    ).toBe('<p>🖼 report.png</p>');
    expect(htmlWithImagesNamed('<p><img data-id="f-1"></p>')).toBe('<p>🖼</p>');
  });

  it('names an image on a web address inside a link to it', () => {
    expect(
      htmlWithImagesNamed(
        '<p><img alt="foto.png" src="https://aura.lab/api/crm/media/f-1?expires=1"></p>',
      ),
    ).toBe('<p><a href="https://aura.lab/api/crm/media/f-1?expires=1">🖼 foto.png</a></p>');
  });

  it('keeps the link an image already sits in', () => {
    expect(
      htmlWithImagesNamed(
        '<p><a href="https://example.org/page"><img alt="foto" src="https://example.org/foto.png"></a></p>',
      ),
    ).toBe('<p><a href="https://example.org/page">🖼 foto</a></p>');
  });

  it('leaves a text without images as it is', () => {
    const html = '<p>senza <strong>immagini</strong></p>';
    expect(htmlWithImagesNamed(html)).toBe(html);
  });

  it('gives the editor a text it no longer drops', () => {
    const html = '<p><img alt="a.png" src="/a.png"> visto</p>';
    expect(mailEditorDrops(html)).toBe(true);
    expect(mailEditorDrops(htmlWithImagesNamed(html))).toBe(false);
  });
});
