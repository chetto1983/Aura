/**
 * Brings up the phone's keyboard on its field, which is disabled until this press and again once it
 * loses the focus (BrowserStage.tsx): nothing else can give it the focus and with it a keyboard over
 * the page.
 */
export function showKeyboard(field: HTMLInputElement | null) {
  if (field === null) return;
  field.disabled = false;
  field.focus({ preventScroll: true });
}
