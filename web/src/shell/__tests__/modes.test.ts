import { describe, expect, it } from 'vitest';
import { MODES, PHONE_DRAWER_PAGES, isMoreMode, visibleModes } from '../modes';

describe('the surfaces', () => {
  it('are everyone’s, Strumenti included', () => {
    expect(visibleModes(MODES)).toEqual([...MODES]);
    expect(MODES).toContain('governance');
  });

  it('lists only surfaces that exist — no disabled placeholders', () => {
    // 'tree' and 'displays' were disabled tabs for as long as they were listed. A nav
    // entry is a claim that something is there; these never were.
    expect(MODES).not.toContain('tree');
    expect(MODES).not.toContain('displays');
  });
});

describe('the surface of a module', () => {
  it('leaves the list while its module is off', () => {
    expect(visibleModes(MODES, ['crm'])).toContain('crm');
    expect(visibleModes(MODES, [])).toEqual(MODES.filter((mode) => mode !== 'crm'));
  });

  it('stays while the server has not said which modules are on', () => {
    expect(visibleModes(MODES, undefined)).toContain('crm');
  });
});

describe('the phone’s two lists of pages', () => {
  it('hold every surface once between the drawer and Altro', () => {
    const listed = [...PHONE_DRAWER_PAGES, ...MODES.filter(isMoreMode)];
    expect(listed.sort()).toEqual([...MODES].sort());
  });
});
