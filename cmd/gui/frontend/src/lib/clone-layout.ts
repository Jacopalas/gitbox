// TEMPORARY (#547): how an open clone shows, for the smoke test of the
// three layouts. The maintainer keeps one layout after it; this file, its
// Preferences option and the other two layouts go with the switch.
// expandedRepo in App.svelte stays the one record of which clone is open;
// this switch only chooses how that clone is drawn.
import { writable } from 'svelte/store';

export const CLONE_LAYOUTS = ['full', 'split', 'inline'] as const;
export type CloneLayout = typeof CLONE_LAYOUTS[number];

const KEY = 'gitbox.temporary.cloneLayout';

// The choice lives in this window's storage, not in gitbox.json: a
// temporary switch must not add a config key. Storage can be missing or
// refuse access, and the default then holds.
function read(): CloneLayout {
  try {
    const saved = window.localStorage.getItem(KEY);
    return CLONE_LAYOUTS.find((l) => l === saved) ?? 'full';
  } catch {
    return 'full';
  }
}

export const cloneLayout = writable<CloneLayout>(read());

export function setCloneLayout(layout: CloneLayout) {
  cloneLayout.set(layout);
  try { window.localStorage.setItem(KEY, layout); } catch { /* the choice lasts for this run */ }
}
