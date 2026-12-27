import { describe, expect, it } from 'vitest';
import {
  ADMIN_MODES,
  MODES,
  PHONE_DRAWER_PAGES,
  isAdminMode,
  isMoreMode,
  visibleModes,
} from '../modes';

describe('admin-mode gating (MUSR-01 / D-03)', () => {
  it('marks only governance as admin-only', () => {
    // Settings opened to members (spec A1, 2026-11-20): its admin panes are filtered by the
    // section rail, not by hiding the whole surface.
    expect(ADMIN_MODES).toEqual(['governance']);
    expect(isAdminMode('settings')).toBe(false);
    expect(isAdminMode('governance')).toBe(true);
    expect(isAdminMode('chat')).toBe(false);
    expect(isAdminMode('documents')).toBe(false);
  });

  it('keeps the full mode list for an admin', () => {
    expect(visibleModes(MODES, true)).toEqual([...MODES]);
  });

  it('offers Studio to every identity, beside Chat', () => {
    // Generating is not an operator privilege: the Studio is gated by the server's own
    // identity scope, not by governance.write, so it must survive the non-admin filter.
    expect(MODES).toEqual([
      'chat',
      'posta',
      'board',
      'crm',
      'studio',
      'graph',
      'governance',
      'documents',
      'settings',
    ]);
    expect(isAdminMode('studio')).toBe(false);
    expect(visibleModes(MODES, false)).toContain('studio');
    // The work board is the identity's own, shared with its agent: no operator privilege either.
    expect(isAdminMode('board')).toBe(false);
    expect(visibleModes(MODES, false)).toContain('board');
    // The team CRM is every member's: Relaticle names each one as the writer of their own calls.
    expect(isAdminMode('crm')).toBe(false);
    expect(visibleModes(MODES, false)).toContain('crm');
    // Every member reads their own mail: Posta is no operator privilege.
    expect(isAdminMode('posta')).toBe(false);
    expect(visibleModes(MODES, false)).toContain('posta');
  });

  it('lists only surfaces that exist — no disabled placeholders', () => {
    // 'tree' and 'displays' were disabled tabs for as long as they were listed. A nav
    // entry is a claim that something is there; these never were.
    expect(MODES).not.toContain('tree');
    expect(MODES).not.toContain('displays');
  });

  it('drops the admin-only surfaces for a non-admin, and keeps Settings', () => {
    const desktop = visibleModes(MODES, false);
    expect(desktop).toContain('settings');
    expect(desktop).not.toContain('governance');
    expect(desktop).toContain('chat');

    expect(desktop).toContain('documents');
  });
});

describe('the surface of a module', () => {
  it('leaves everyone’s list while its module is off, the administrator’s included', () => {
    expect(visibleModes(MODES, true, ['crm'])).toContain('crm');
    expect(visibleModes(MODES, false, ['crm'])).toContain('crm');
    for (const isAdmin of [true, false]) {
      const off = visibleModes(MODES, isAdmin, []);
      expect(off).not.toContain('crm');
      expect(off).toHaveLength(visibleModes(MODES, isAdmin).length - 1);
    }
  });

  it('stays while the server has not said which modules are on', () => {
    expect(visibleModes(MODES, false, undefined)).toContain('crm');
  });
});

describe('the phone’s two lists of pages', () => {
  it('hold every surface once between the drawer and Altro', () => {
    const listed = [...PHONE_DRAWER_PAGES, ...MODES.filter(isMoreMode)];
    expect(listed.sort()).toEqual([...MODES].sort());
  });
});
