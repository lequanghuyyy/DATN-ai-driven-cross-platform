import { useEffect, useState } from 'react';

/**
 * Tracks a CSS media query from React.
 *
 * POS needs to know whether it is in the side-by-side desktop layout or the one-pane mobile
 * layout, because the two layouts have different accessibility semantics: on desktop the
 * catalogue and the current order are both visible, and there is no tab list to describe.
 * Hiding a pane with CSS alone would leave two tabpanels in the accessibility tree while only
 * one is on screen. This hook keeps the rendered structure equal to the visible structure.
 *
 * jsdom does not implement `matchMedia`; callers get `fallback` there, which keeps unit tests
 * on the mobile layout unless they install their own matchMedia stub.
 */
export function useMediaQuery(query: string, fallback = false): boolean {
  const read = () => (
    typeof window !== 'undefined' && typeof window.matchMedia === 'function'
      ? window.matchMedia(query).matches
      : fallback
  );
  const [matches, setMatches] = useState(read);

  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
    const media = window.matchMedia(query);
    const update = () => setMatches(media.matches);
    update();
    media.addEventListener('change', update);
    return () => media.removeEventListener('change', update);
  }, [fallback, query]);

  return matches;
}
