// What the mail ('html') mode of RichTextEditor keeps of an HTML body, read off the extensions
// it loads (StarterKit 3.35 without blockquote, code, codeBlock, heading, horizontalRule and
// strike): the tags their parseHTML rules match and the attributes they read. Anything else
// in a draft is dropped when the editor opens it.

/** Links reach the recipient's client: web and mail addresses only. The Link mark applies it
 * to the links it parses and to setLink alike. */
export const MAIL_HREF = /^(?:https?:\/\/\S|mailto:\S)/i;

const KEPT: Readonly<Record<string, readonly string[]>> = {
  p: [],
  br: [],
  strong: [],
  b: [],
  em: [],
  i: [],
  u: [],
  ul: [],
  li: [],
  ol: ['start', 'type'],
  a: ['href', 'target', 'rel', 'class', 'title'],
};

/** The parser's own wrappers: their tags are not the draft's, their attributes are. */
const WRAPPERS = new Set(['html', 'head', 'body']);

/** True when opening `html` in the mail editor would lose a tag, an attribute or a link. */
export function mailEditorDrops(html: string): boolean {
  const doc = new DOMParser().parseFromString(html, 'text/html');
  return [...doc.querySelectorAll('*')].some((element) => {
    const tag = element.localName;
    const kept = WRAPPERS.has(tag) ? [] : KEPT[tag];
    if (kept === undefined) return true;
    if (element.getAttributeNames().some((name) => !kept.includes(name))) return true;
    return tag === 'a' && !MAIL_HREF.test(element.getAttribute('href') ?? '');
  });
}

/** True when `html` carries nothing to read: no text and no image, as an emptied editor. */
export function blankHtml(html: string): boolean {
  const body = new DOMParser().parseFromString(html, 'text/html').body;
  return body.textContent.trim() === '' && body.querySelector('img') === null;
}

/** `html` with each image written as its name ("🖼 logo.png"), for an editor that keeps no
 * image: the reader sees that one is there, and opens it when its source is a web address. The
 * name is the image's alt, else its file. */
export function htmlWithImagesNamed(html: string): string {
  const doc = new DOMParser().parseFromString(html, 'text/html');
  const images = [...doc.body.querySelectorAll('img')];
  if (images.length === 0) return html;
  for (const image of images) {
    const src = image.getAttribute('src') ?? '';
    const file = src.split(/[?#]/)[0]?.split('/').pop() ?? '';
    const alt = image.getAttribute('alt')?.trim() ?? '';
    const name = alt === '' ? file : alt;
    const named = doc.createTextNode(name === '' ? '🖼' : `🖼 ${name}`);
    // An image already inside a link keeps that link: an anchor in an anchor would empty the outer.
    if (!MAIL_HREF.test(src) || image.closest('a') !== null) {
      image.replaceWith(named);
      continue;
    }
    const link = doc.createElement('a');
    link.setAttribute('href', src);
    link.append(named);
    image.replaceWith(link);
  }
  return doc.body.innerHTML;
}
