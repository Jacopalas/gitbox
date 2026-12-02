// reducedMotion follows the system's reduced-motion setting. The clone page
// turns every transition into a short fade while it is on (#546).
import { readable } from 'svelte/store';

const QUERY = '(prefers-reduced-motion: reduce)';

export const reducedMotion = readable(false, (set) => {
  let media: MediaQueryList;
  try {
    media = window.matchMedia(QUERY);
  } catch {
    return;
  }
  const follow = () => set(media.matches);
  follow();
  media.addEventListener?.('change', follow);
  return () => media.removeEventListener?.('change', follow);
});
