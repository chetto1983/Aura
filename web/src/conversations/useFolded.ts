import { useState } from 'react';

const PREFIX = 'aura.list.folded.';

function read(section: string): boolean {
  try {
    return localStorage.getItem(PREFIX + section) === '1';
  } catch {
    return false;
  }
}

/** Whether a section of the chat list is folded, as this device last left it. */
export function useFolded(section: string): [boolean, () => void] {
  const [folded, setFolded] = useState(() => read(section));
  function toggle() {
    setFolded(!folded);
    try {
      if (folded) localStorage.removeItem(PREFIX + section);
      else localStorage.setItem(PREFIX + section, '1');
    } catch {
      // A device that keeps nothing still folds until the page is left.
    }
  }
  return [folded, toggle];
}
