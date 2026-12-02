// The Git terms toggle (#546, #548). The clone page names each state and
// action in plain words; while the toggle is on, which is the default, the
// Git term and the commit hashes show beside them. It is one switch for the
// window: the History tab reads it, and so do the save and publish panels.
// It lives in this window's storage, like the clone layout: a display
// choice needs no key in gitbox.json. Storage can be missing or refuse
// access, and the default then holds.
import { writable } from 'svelte/store';

const KEY = 'gitbox.gitTerms';

function read(): boolean {
  try {
    return window.localStorage.getItem(KEY) !== 'off';
  } catch {
    return true;
  }
}

export const gitTerms = writable<boolean>(read());

export function setGitTerms(on: boolean) {
  gitTerms.set(on);
  try { window.localStorage.setItem(KEY, on ? 'on' : 'off'); } catch { /* the choice lasts for this run */ }
}

// The Git term beside each plain label (the Vocabulary of #546). Git's own
// words read the same in every language.
export const GIT_TERM = {
  save: 'commit',
  branch: 'branch',
  here: 'HEAD',
  unsaved: 'working tree',
  publish: 'push',
  update: 'pull --ff-only',
  unpublished: 'ahead',
  incoming: 'behind',
  conflict: 'conflict',
  diverged: 'diverged',
  detached: 'detached HEAD',
  noUpstream: 'no upstream',
  upstream: 'upstream',
} as const;
