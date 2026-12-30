import { vi } from 'vitest';
import { THREAD_ATTRIBUTE } from '../useHeldCard';

// A layout jsdom does not have: a thread of 600 px, 200 px a message.
export const PX = 200;
const isThread = (element: Element) => element.hasAttribute(THREAD_ATTRIBUTE);
const all = (element: Element) => [...element.querySelectorAll('[data-message-id]')];
const clientHeight = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'clientHeight');

export function layOut() {
  Object.defineProperty(HTMLElement.prototype, 'clientHeight', {
    configurable: true,
    get(this: HTMLElement) {
      return isThread(this) ? 600 : 0;
    },
  });
  Object.defineProperty(HTMLElement.prototype, 'scrollHeight', {
    configurable: true,
    get(this: HTMLElement) {
      return isThread(this) ? all(this).length * PX : 0;
    },
  });
  vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
    const viewport = this.closest(`[${THREAD_ATTRIBUTE}]`);
    const at = viewport === null ? -1 : all(viewport).indexOf(this);
    if (viewport === null || at < 0) return new DOMRect(0, 0, 100, isThread(this) ? 600 : 0);
    return new DOMRect(0, at * PX - viewport.scrollTop, 100, PX);
  });
  const goTo = (viewport: Element, top: number) => {
    const end = Math.max(0, viewport.scrollHeight - viewport.clientHeight);
    viewport.scrollTop = Math.min(Math.max(0, top), end);
    viewport.dispatchEvent(new Event('scroll'));
  };
  vi.spyOn(Element.prototype, 'scrollTo').mockImplementation(function (
    this: Element,
    to?: ScrollToOptions | number,
  ) {
    if (typeof to === 'object') goTo(this, to.top ?? 0);
  });
  vi.spyOn(Element.prototype, 'scrollIntoView').mockImplementation(function (this: Element) {
    const viewport = this.closest(`[${THREAD_ATTRIBUTE}]`);
    if (viewport !== null) goTo(viewport, viewport.scrollTop + this.getBoundingClientRect().top);
  });
}

/** With vi.restoreAllMocks, undoes layOut. */
export function putLayoutBack() {
  if (clientHeight !== undefined)
    Object.defineProperty(HTMLElement.prototype, 'clientHeight', clientHeight);
  Reflect.deleteProperty(HTMLElement.prototype, 'scrollHeight');
}
