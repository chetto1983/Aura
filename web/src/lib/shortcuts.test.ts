import { describe, expect, it } from 'vitest';
import { ariaKeys, isTypingTarget, pressed, shortcutsFor } from './shortcuts';

function key(key: string, more: Partial<Parameters<typeof pressed>[1]> = {}) {
  return {
    key,
    ctrlKey: false,
    metaKey: false,
    altKey: false,
    shiftKey: false,
    target: document.body,
    ...more,
  };
}

describe('the registry', () => {
  it('lists an area with the global keys, never another area', () => {
    const list = shortcutsFor('documents.list').map((s) => `${s.area}:${s.id}`);
    expect(list).toEqual([
      'global:help',
      'documents.list:search',
      'documents.list:next',
      'documents.list:previous',
      'documents.list:open',
      'documents.list:upload',
      'documents.list:leave',
    ]);
    expect(shortcutsFor('documents.detail').every((s) => s.area !== 'documents.list')).toBe(true);
  });

  it('spells aria-keyshortcuts as the attribute wants it', () => {
    expect(ariaKeys('documents.detail', 'save')).toBe('Control+S Meta+S');
    expect(ariaKeys('documents.detail', 'previous')).toBe('ArrowLeft');
    expect(ariaKeys('documents.list', 'upload')).toBe('U');
    expect(ariaKeys('documents.list', 'search')).toBe('/');
  });
});

describe('pressed', () => {
  const input = document.createElement('input');
  const area = document.createElement('textarea');
  const editable = document.createElement('div');
  editable.setAttribute('contenteditable', 'true');

  it('takes a plain key outside a field, and no modifier with it', () => {
    expect(pressed('j', key('j'))).toBe(true);
    expect(pressed('j', key('J', { shiftKey: true }))).toBe(false);
    expect(pressed('j', key('j', { ctrlKey: true }))).toBe(false);
    expect(pressed('j', key('j', { altKey: true }))).toBe(false);
    expect(pressed('?', key('?', { shiftKey: true }))).toBe(true);
    expect(pressed('ArrowLeft', key('ArrowLeft'))).toBe(true);
  });

  it.each([input, area, editable])('never fires a plain key inside %s', (target) => {
    for (const keys of ['j', '/', '?', 'Escape', 'ArrowLeft', 'Enter']) {
      expect(pressed(keys, key(keys, { target }))).toBe(false);
    }
  });

  it('fires Mod+s with Ctrl or ⌘, in a field too, since it types nothing', () => {
    expect(pressed('Mod+s', key('s', { ctrlKey: true }))).toBe(true);
    expect(pressed('Mod+s', key('s', { metaKey: true, target: input }))).toBe(true);
    expect(pressed('Mod+s', key('s'))).toBe(false);
  });
});

describe('isTypingTarget', () => {
  function element(html: string): Element {
    const host = document.createElement('div');
    host.innerHTML = html;
    const first = host.firstElementChild;
    if (first === null) throw new Error(`nothing in ${html}`);
    return first;
  }

  it.each([
    ['<input />'],
    ['<textarea></textarea>'],
    ['<select></select>'],
    ['<div contenteditable="true"></div>'],
    ['<button role="combobox"></button>'],
    ['<div role="listbox"></div>'],
  ])('%s reads keys for itself', (html) => {
    expect(isTypingTarget(element(html))).toBe(true);
  });

  it('counts an element inside a field', () => {
    const inside = element('<div role="listbox"><span></span></div>').firstChild;
    expect(isTypingTarget(inside)).toBe(true);
  });

  it.each([['<button></button>'], ['<article tabindex="0"></article>']])('%s does not', (html) => {
    expect(isTypingTarget(element(html))).toBe(false);
  });

  it('is false for no target', () => {
    expect(isTypingTarget(null)).toBe(false);
  });
});

it('leaves the arrows to a box that scrolls with them, and only the arrows', () => {
  const box = document.createElement('div');
  box.setAttribute('data-arrows-scroll', '');
  expect(pressed('ArrowLeft', key('ArrowLeft', { target: box }))).toBe(false);
  expect(pressed('ArrowRight', key('ArrowRight', { target: box }))).toBe(false);
  expect(pressed('Escape', key('Escape', { target: box }))).toBe(true);
});
