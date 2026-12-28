import type { Element, Root, RootContent } from 'hast';

export const BUBBLE_CLASS = 'aura-bubble';

const PROSE = new Set(['p', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'ul', 'ol', 'blockquote']);
const WIDE = ['table', 'pre', 'img'];

/** Whether an element has one of these tags somewhere inside. */
export function holds(node: Element | undefined, tags: readonly string[]): boolean {
  return (
    node?.children.some(
      (child) => child.type === 'element' && (tags.includes(child.tagName) || holds(child, tags)),
    ) ?? false
  );
}

/** Wraps each run of an answer's words in a bubble. A table, code or a picture, on its own or
 *  inside a list or a quote, stays outside at the width of the column. */
export function rehypeBubbles() {
  return (tree: Root) => {
    const out: RootContent[] = [];
    let bubble: Element | undefined;
    for (const node of tree.children) {
      if (node.type === 'element' && PROSE.has(node.tagName) && !holds(node, WIDE)) {
        if (bubble === undefined) {
          const properties = { className: [BUBBLE_CLASS] };
          bubble = { type: 'element', tagName: 'div', properties, children: [] };
          out.push(bubble);
        }
        bubble.children.push(node);
        continue;
      }
      // The line breaks between blocks neither open a bubble nor close one.
      if (node.type !== 'text' || node.value.trim() !== '') bubble = undefined;
      out.push(node);
    }
    tree.children = out;
  };
}
