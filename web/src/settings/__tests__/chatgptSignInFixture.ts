import { vi } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';

/** What the tests of the sign-in need from a popup: its document, and being closed or focused. */
export function signInPopup() {
  const events = new EventTarget();
  return {
    addEventListener: events.addEventListener.bind(events),
    dispatchEvent: events.dispatchEvent.bind(events),
    closed: false,
    document: document.implementation.createHTMLDocument(''),
    location: { href: '' },
    opener: window as unknown,
    focus: vi.fn(),
    close: vi.fn(),
  };
}

/** Whether the tab is on screen. A hidden one prepares no browser. */
export function showTab(state: 'visible' | 'hidden') {
  vi.spyOn(document, 'visibilityState', 'get').mockReturnValue(state);
}

export function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status });
}

export async function pressLogin() {
  const button = await screen.findByRole<HTMLButtonElement>('button', {
    name: 'Continue with ChatGPT',
  });
  await waitFor(() => {
    if (button.disabled) throw new Error('the button cannot be pressed');
  });
  fireEvent.click(button);
}
