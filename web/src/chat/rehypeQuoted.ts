import type { Element, ElementContent, Root } from 'hast';

const QUOTED_CLASS = 'language-quoted';

/** Draws as prose the block the server sends other people's words in (server_display_watch.go). It
 *  arrives as code so that nothing in it is read as Markdown, and leaves as text and line breaks. After
 *  rehypeCitations, or an [n] of theirs would become a source. */
export function rehypeQuoted() {
  return (tree: Root) => {
    tree.children = tree.children.flatMap((node) => {
      const words = node.type === 'element' ? quotedWords(node) : undefined;
      return words === undefined ? [node] : paragraphs(words);
    });
  };
}

function quotedWords(node: Element): string | undefined {
  const [code] = node.children;
  if (node.tagName !== 'pre' || code?.type !== 'element') return undefined;
  const { className } = code.properties;
  if (!Array.isArray(className) || !className.includes(QUOTED_CLASS)) return undefined;
  const [words] = code.children;
  return words?.type === 'text' ? words.value : '';
}

function paragraphs(text: string): Element[] {
  return text
    .trim()
    .split(/\n{2,}/)
    .map((block) => ({
      type: 'element',
      tagName: 'p',
      properties: {},
      children: block.split('\n').flatMap((line, i): ElementContent[] =>
        i === 0
          ? [{ type: 'text', value: line }]
          : [
              { type: 'element', tagName: 'br', properties: {}, children: [] },
              { type: 'text', value: `\n${line}` },
            ],
      ),
    }));
}
