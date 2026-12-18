import { afterEach, describe, expect, it } from 'vitest';
import { focusFirstWhenLost, trapTabKey } from '../focusTrap';

function byId(id: string): HTMLElement {
  const element = document.getElementById(id);
  if (element === null) throw new Error(`no #${id}`);
  return element;
}

function mount() {
  document.body.innerHTML = `
    <button id="behind">behind</button>
    <div id="dialog">
      <div id="root" tabindex="-1">
        <button id="first">first</button>
        <details><summary id="summary">more</summary></details>
        <button id="middle">middle</button>
        <button id="last">last</button>
        <button id="off" disabled>off</button>
      </div>
    </div>`;
  return byId('dialog');
}

/** Presses Tab with focus on `from` and reports whether the trap moved focus itself. */
function tab(dialog: HTMLElement, from: HTMLElement, shiftKey = false) {
  from.focus();
  const event = new KeyboardEvent('keydown', { key: 'Tab', shiftKey, cancelable: true });
  trapTabKey(event, dialog);
  return { moved: event.defaultPrevented, active: document.activeElement };
}

afterEach(() => {
  document.body.innerHTML = '';
});

describe('trapTabKey', () => {
  it('wraps from the last enabled element to the first, and back', () => {
    const dialog = mount();
    expect(tab(dialog, byId('last'))).toEqual({ moved: true, active: byId('first') });
    expect(tab(dialog, byId('first'), true)).toEqual({ moved: true, active: byId('last') });
  });

  it('enters at the edge it moves towards from a root focused by script', () => {
    const dialog = mount();
    expect(tab(dialog, byId('root'), true)).toEqual({ moved: true, active: byId('last') });
    expect(tab(dialog, byId('root'))).toEqual({ moved: true, active: byId('first') });
  });

  it('leaves the browser to move on from an element outside the tab order mid-root', () => {
    const dialog = mount();
    const note = document.createElement('p');
    note.tabIndex = -1;
    byId('middle').before(note);
    expect(tab(dialog, note)).toEqual({ moved: false, active: note });
    expect(tab(dialog, note, true)).toEqual({ moved: false, active: note });
  });

  it('wraps from an element outside the tab order past either edge', () => {
    const dialog = mount();
    const after = document.createElement('h2');
    after.tabIndex = -1;
    byId('off').after(after);
    const before = document.createElement('h2');
    before.tabIndex = -1;
    byId('first').before(before);
    expect(tab(dialog, after)).toEqual({ moved: true, active: byId('first') });
    expect(tab(dialog, before, true)).toEqual({ moved: true, active: byId('last') });
    // Towards the root's inside, the browser moves on as usual.
    expect(tab(dialog, after, true)).toEqual({ moved: false, active: after });
    expect(tab(dialog, before)).toEqual({ moved: false, active: before });
  });

  it('leaves focus outside the dialog, such as in a dialog opened over it', () => {
    const dialog = mount();
    expect(tab(dialog, byId('behind'))).toEqual({ moved: false, active: byId('behind') });
    expect(tab(dialog, byId('behind'), true)).toEqual({ moved: false, active: byId('behind') });
  });

  it('leaves the browser to move between elements in the tab order', () => {
    const dialog = mount();
    expect(tab(dialog, byId('middle')).moved).toBe(false);
    expect(tab(dialog, byId('middle'), true).moved).toBe(false);
    expect(tab(dialog, byId('summary'))).toEqual({ moved: false, active: byId('summary') });
    expect(tab(dialog, byId('summary'), true)).toEqual({ moved: false, active: byId('summary') });
  });
});

describe('focusFirstWhenLost', () => {
  const flush = () => new Promise((resolve) => setTimeout(resolve, 0));
  function lostIn() {
    document.body.innerHTML = '<input id="composer"><div id="root"></div>';
    return byId('root');
  }
  const control = (root: HTMLElement, disabled = false) => {
    const button = document.createElement('button');
    button.disabled = disabled;
    root.append(button);
    return button;
  };

  it('focuses the first enabled control at once when root has one', () => {
    const root = lostIn();
    control(root, true);
    const enabled = control(root);
    focusFirstWhenLost(root);
    expect(document.activeElement).toBe(enabled);
  });

  it('waits for content that mounts later', async () => {
    const root = lostIn();
    focusFirstWhenLost(root);
    expect(document.activeElement).toBe(document.body);
    const later = control(root);
    await flush();
    expect(document.activeElement).toBe(later);
  });

  it('leaves focus that sits somewhere', async () => {
    const root = lostIn();
    const composer = byId('composer');
    composer.focus();
    focusFirstWhenLost(root);
    control(root);
    await flush();
    expect(document.activeElement).toBe(composer);
  });

  it('stops waiting once cancelled', async () => {
    const root = lostIn();
    focusFirstWhenLost(root)();
    control(root);
    await flush();
    expect(document.activeElement).toBe(document.body);
  });
});
