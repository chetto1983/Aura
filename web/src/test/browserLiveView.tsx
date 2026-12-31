import { fireEvent, render, screen } from '@testing-library/react';
import { vi } from 'vitest';
import { BrowserLiveView } from '../browserLive/BrowserLiveView';
import { frame, layOut, stubLiveBrowser } from './liveBrowser';

// The live view of the browser on its fakes (liveBrowser.ts), and the ways into it.

export const PHONE = { desktop: false, touch: true };
export const DESKTOP = { desktop: true, touch: false };
export const NOTICE = 'aura.browser.control-notice';

export const stage = () => screen.getByRole('application');
export const picture = () => screen.getByRole('img');
/** Who has the page, as the view tells a screen reader at every change. */
export const who = () => document.querySelector('p[aria-live="polite"]')?.textContent;
export const AURAS = 'Il controllo è di Aura';
/** What the view says over the page; it is always there to be heard, with or without words. */
export const words = () => screen.getByRole('status').textContent;
export const button = (name: string) => screen.getByRole('button', { name });

export function openView(kind = PHONE, session = 'portal') {
  const live = stubLiveBrowser(kind);
  const onClose = vi.fn();
  const view = render(<BrowserLiveView session={session} onClose={onClose} />);
  return { ...view, onClose, live };
}

/** Opens the view on a device that knows the notice and takes control. */
export async function openViewInControl(kind = PHONE) {
  localStorage.setItem(NOTICE, 'seen');
  const view = openView(kind);
  frame(360);
  layOut(picture(), 360, 676);
  fireEvent.click(button('Prendi il controllo'));
  await screen.findByRole('button', { name: /^Riconsegna/ });
  return view;
}
