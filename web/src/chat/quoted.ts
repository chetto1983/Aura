import type { Element, ElementContent, Root } from 'hast';

// The server sends other people's words in a fence of this language (server_display_watch.go), so that
// nothing in them is read as Markdown. They are no code: a person reads and copies the words alone.
const QUOTED = 'quoted';

const FENCED = /^(`{3,})([^`\n]*)\n([\s\S]*?)\n\1`*$/gm;

/** An answer's text as it is copied: a quoted block is its words, and other code keeps its fence. */
export function withQuotedWords(markdown: string): string {
  return markdown.replace(
    FENCED,
    (block: string, _fence: string, language: string, words: string) =>
      language === QUOTED ? words : block,
  );
}

/** Draws a quoted block as prose, its words as text and line breaks. After rehypeCitations, or an [n] of
 *  theirs would become a source. */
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
  if (!Array.isArray(className) || !className.includes(`language-${QUOTED}`)) return undefined;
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
