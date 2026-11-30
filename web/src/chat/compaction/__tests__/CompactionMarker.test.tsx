import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import '../../../i18n/i18n';
import { CompactionMarker } from '../CompactionMarker';
import type { CompactionState } from '../api';

// The marker exists because the boundary it draws was invisible: the ladder has been
// compacting at half the window since 2026-08-16, and the operator saw a full transcript with
// no way to tell which part of it the model could still read.

const COMPACTED: CompactionState = {
  source_turns: 9,
  made_at_seq: 14,
  summary: 'The operator asked about skills; Aura listed them.',
  tokens_before: 41000,
  tokens_after: 2600,
};

describe('CompactionMarker', () => {
  it('says what the compaction did', () => {
    render(<CompactionMarker state={COMPACTED} />);

    expect(screen.getByText('Context compacted')).toBeTruthy();
    expect(screen.getByText(/9 earlier turns/)).toBeTruthy();
    // The context gauge reads the last request's input, so it cannot move until the next
    // turn: the marker says what that turn will start from (lab VM 2026-11-29, 81.6k before
    // and after /compact).
    expect(screen.getByText(/next turn starts from 2.6k tokens instead of 41k/)).toBeTruthy();
  });

  // The separators are drawn, not read: the first one of every line is clipped, and none of
  // them is part of what the button is called. jsdom computes no layout, so it does not space
  // the parts as a browser does (each is a flex box); the pattern allows for that and nothing
  // else.
  it('names the button by its parts, without the separators', () => {
    render(<CompactionMarker state={COMPACTED} />);

    expect(
      screen.getByRole('button', {
        name: /^Context compacted\s*9 earlier turns condensed into a summary\s*next turn starts from 2\.6k tokens instead of 41k$/,
      }),
    ).toBeTruthy();
  });

  // Machine-facing text, disclosed on demand: a page of summary rendered inline would bury
  // the turns the marker sits between.
  it('keeps the summary behind a disclosure', () => {
    render(<CompactionMarker state={COMPACTED} />);
    const toggle = screen.getByRole('button');

    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByText(COMPACTED.summary)).toBeNull();

    fireEvent.click(toggle);

    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    expect(screen.getByText(COMPACTED.summary)).toBeTruthy();
    // The one thing an operator must not have to guess about a "compacted" conversation.
    expect(screen.getByText(/Every turn is still stored/)).toBeTruthy();

    fireEvent.click(toggle);
    expect(screen.queryByText(COMPACTED.summary)).toBeNull();
  });

  // The stored row does not remember the token counts, so a marker restored from a page
  // reload shows the boundary without inventing numbers for it.
  it('omits the token counts a re-read cannot know', () => {
    render(<CompactionMarker state={{ source_turns: 9, made_at_seq: 14, summary: 'condensed' }} />);

    expect(screen.queryByText(/tokens/)).toBeNull();
    expect(screen.getByText(/9 earlier turns/)).toBeTruthy();
  });

  it('offers no disclosure when there is no summary text to disclose', () => {
    render(<CompactionMarker state={{ source_turns: 2, made_at_seq: 4, summary: '' }} />);

    expect(screen.getByRole('button').hasAttribute('disabled')).toBe(true);
  });
});
