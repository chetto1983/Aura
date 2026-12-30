// The daemon serves a CRM file at /api/crm/media/<uuid>, signed by Relaticle for 30 minutes
// (internal/agui/crm_media_api.go). The rich text editor keeps only web addresses (MAIL_HREF), so
// the daemon's links become absolute on this origin before it opens them. A write sends them back
// absolute, and Relaticle stores any /media/<uuid> link as its own stable one.

const MEDIA_PATH = '/api/crm/media/';

/** `href` as a link to one CRM file of this origin, undefined for any other link. */
export function mediaLink(href: string, origin = window.location.origin): URL | undefined {
  if (!URL.canParse(href, origin)) return undefined;
  const url = new URL(href, origin);
  if (url.origin !== origin || !url.pathname.startsWith(MEDIA_PATH)) return undefined;
  const id = url.pathname.slice(MEDIA_PATH.length);
  return id === '' || id.includes('/') ? undefined : url;
}

const SIGNED = /(\/api\/crm\/media\/[^/?"\\]+)\?expires=([0-9]+)(?:&amp;|&)signature=([0-9a-f]+)/g;

/** The signed address of `link`'s file that lives longest, among `link`'s own and those in `read`,
 * the CRM's answers as cached. A rich text keeps the address it opened with. */
export function freshestMediaLink(link: URL, read: readonly unknown[]): string {
  let expires = Number(link.searchParams.get('expires'));
  let address = link.pathname + link.search;
  for (const [, path, until = '', signature = ''] of JSON.stringify(read).matchAll(SIGNED)) {
    if (path !== link.pathname || Number(until) <= expires) continue;
    expires = Number(until);
    address = `${link.pathname}?expires=${until}&signature=${signature}`;
  }
  return address;
}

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
