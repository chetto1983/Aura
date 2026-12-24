import type { TFunction } from 'i18next';

type Kind =
  | 'title'
  | 'text'
  | 'button'
  | 'link'
  | 'image'
  | 'chart'
  | 'field'
  | 'table'
  | 'row'
  | 'cell'
  | 'item'
  | 'part';

// A Map: the tag is the page's word, and an object answers to 'constructor'.
const KINDS: ReadonlyMap<string, Kind> = new Map(
  Object.entries<Kind>({
    h1: 'title',
    h2: 'title',
    h3: 'title',
    h4: 'title',
    h5: 'title',
    h6: 'title',
    p: 'text',
    span: 'text',
    b: 'text',
    strong: 'text',
    em: 'text',
    small: 'text',
    label: 'text',
    text: 'text',
    button: 'button',
    a: 'link',
    img: 'image',
    picture: 'image',
    video: 'image',
    svg: 'chart',
    canvas: 'chart',
    g: 'chart',
    path: 'chart',
    rect: 'chart',
    circle: 'chart',
    line: 'chart',
    polygon: 'chart',
    input: 'field',
    textarea: 'field',
    select: 'field',
    table: 'table',
    tr: 'row',
    td: 'cell',
    th: 'cell',
    li: 'item',
  }),
);

export interface Target {
  readonly kind: 'element' | 'area';
  readonly tag?: string;
  readonly text?: string;
}

/** What a pin points at, in a person's words: never the tag nor the selector. */
export function targetName({ kind, tag, text }: Target, t: TFunction): string {
  if (kind === 'area') return t('artifacts.pins.kind.area');
  const name = t(`artifacts.pins.kind.${KINDS.get(tag ?? '') ?? 'part'}`);
  return text === undefined || text === '' ? name : t('artifacts.pins.named', { name, text });
}
