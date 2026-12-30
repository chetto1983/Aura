import { useEffect, useState } from 'react';

/** Less than this is the browser's own bar, which comes and goes: a keyboard takes more. */
const KEYBOARD = 120;

interface VisibleArea {
  readonly top: number;
  readonly height: number;
}

function covered(viewport: VisualViewport): VisibleArea | undefined {
  if (viewport.scale !== 1 || window.innerHeight - viewport.height < KEYBOARD) return undefined;
  return { top: viewport.offsetTop, height: viewport.height };
}

/** The part of the window left in sight while a keyboard is drawn over the page, for a layer that
 * must stay in it. Nothing while the page itself is as high as what is seen of it. */
export function useVisibleArea(enabled: boolean): VisibleArea | undefined {
  const [area, setArea] = useState<VisibleArea>();
  useEffect(() => {
    const viewport = window.visualViewport;
    if (!enabled || !viewport) return undefined;
    const read = () => {
      const next = covered(viewport);
      setArea((now) => (now?.top === next?.top && now?.height === next?.height ? now : next));
    };
    read();
    viewport.addEventListener('resize', read);
    viewport.addEventListener('scroll', read);
    return () => {
      viewport.removeEventListener('resize', read);
      viewport.removeEventListener('scroll', read);
    };
  }, [enabled]);
  return area;
}
