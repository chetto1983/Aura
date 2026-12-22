import { describe, expect, it } from 'vitest';
import { argPairs } from '../approvalArgs';

describe('argPairs', () => {
  it('reads one pair per argument and keeps a value’s own lines', () => {
    expect(
      argPairs('to: a@x.test\nsubject: Re: listino\nbody: Ciao\n  to: b@x.test\n  \n    rientro'),
    ).toEqual([
      { name: 'to', value: 'a@x.test' },
      { name: 'subject', value: 'Re: listino' },
      { name: 'body', value: 'Ciao\nto: b@x.test\n\n  rientro' },
    ]);
  });

  it('keeps an empty and a masked value', () => {
    expect(argPairs('note: \ntoken: ••••')).toEqual([
      { name: 'note', value: '' },
      { name: 'token', value: '••••' },
    ]);
  });

  it('shows arguments that are not an object as one value', () => {
    expect(argPairs('solo testo')).toEqual([{ name: '', value: 'solo testo' }]);
  });

  // parseGatewayArgs's own edges (internal/approvaltext/presentation_gateway.go).
  it('opens an argument on a first line that is indented, and on any line at the margin', () => {
    expect(argPairs('  a: 1\n b: 2')).toEqual([
      { name: '  a', value: '1' },
      { name: ' b', value: '2' },
    ]);
    expect(argPairs('a\n  b\nc')).toEqual([
      { name: '', value: 'a\nb' },
      { name: '', value: 'c' },
    ]);
  });
});
