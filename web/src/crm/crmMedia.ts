// The daemon serves a CRM file at /api/crm/media/<uuid>, signed by Relaticle for 30 minutes
// (internal/agui/crm_media_api.go). The rich text editor keeps only web addresses (MAIL_HREF), so
// the daemon's links become absolute on this origin before it opens them. A write sends them back
// absolute, and Relaticle stores any /media/<uuid> link as its own stable one.

const MEDIA_PATH = '/api/crm/media/';

/** `html` with each daemon file link (a link's href, an image's src) absolute on `origin`. */
export function absoluteMediaLinks(html: string, origin = window.location.origin): string {
  if (!html.includes(MEDIA_PATH)) return html;
  const doc = new DOMParser().parseFromString(html, 'text/html');
  for (const [selector, attribute] of [
    ['a[href]', 'href'],
    ['img[src]', 'src'],
  ] as const) {
    for (const element of doc.body.querySelectorAll(selector)) {
      const value = element.getAttribute(attribute) ?? '';
      if (value.startsWith(MEDIA_PATH)) element.setAttribute(attribute, origin + value);
    }
  }
  return doc.body.innerHTML;
}

/** `html` with a paragraph at its end that links `file` by its name, absolute for the editor. */
export function withFileLinked(
  html: string,
  file: { readonly name: string; readonly url: string },
  origin = window.location.origin,
): string {
  const doc = new DOMParser().parseFromString(html, 'text/html');
  const link = doc.createElement('a');
  link.setAttribute('href', origin + file.url);
  link.textContent = file.name;
  const paragraph = doc.createElement('p');
  paragraph.append(link);
  doc.body.append(paragraph);
  return doc.body.innerHTML;
}
