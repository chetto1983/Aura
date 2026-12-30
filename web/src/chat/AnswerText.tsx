import { useMemo } from 'react';
import { useAuiState } from '@assistant-ui/react';
import type { PluggableList } from 'unified';
import { CitationBubble } from './displays/CitationBubble';
import { turnSources } from './displays/answerSources';
import { CITATION_NUMBER_ATTR, indexSources, rehypeCitations } from './displays/rehypeCitations';
import { FollowedMails } from './FollowedMails';
import { followsNoteOf, followsOf } from './followedMail';
import { MarkdownText, type ExtraMarkdownComponents } from './MarkdownText';
import { rehypeQuoted } from './quoted';
import { rehypeBubbles } from './rehypeBubbles';

/** An answer, drawn from what it told of followed mail when it carries that, else from its text. */
export function AnswerText() {
  const follows = useAuiState((s) => followsOf(s.message));
  const note = useAuiState((s) => followsNoteOf(s.message));
  return (
    <div className="w-full min-w-0 text-base leading-relaxed text-text">
      {follows === undefined ? <Prose /> : <FollowedMails told={follows} note={note} />}
    </div>
  );
}

/** An answer's text, where each [n] its turn has a source for is a button to that source. */
function Prose() {
  const sources = useAuiState((s) => turnSources(s.thread.messages, s.message.index));
  const { plugins, components } = useMemo(() => {
    const byIndex = indexSources(sources);
    const citations: PluggableList = [[rehypeCitations, { byIndex }], rehypeQuoted, rehypeBubbles];
    const span: ExtraMarkdownComponents['span'] = ({ node, children, ...props }) => {
      const number = Number(node?.properties[CITATION_NUMBER_ATTR]);
      const source = byIndex.get(number);
      if (source === undefined) return <span {...props}>{children}</span>;
      return <CitationBubble number={number} source={source} />;
    };
    return { plugins: citations, components: { span } };
  }, [sources]);

  return <MarkdownText constrainProse extraRehypePlugins={plugins} extraComponents={components} />;
}
