// Save and publish on the happy path (#550): what the save panel checks and
// selects, and what the publish panel offers. Go decides whether a write
// may run (cmd/gui/commit.go) and checks again inside the call; this file
// only shapes what the window shows. It has no runtime imports, so
// save.test.mjs can load it alone.
import type { CommitFile, CommitPlan, RepoState } from './types';

// initialSelection ticks every changed file but the new ones: a file Git
// has never seen joins a version only when the user picks it.
export function initialSelection(files: readonly CommitFile[]): Set<string> {
  return new Set(files.filter((f) => f.kind !== 'untracked').map((f) => f.path));
}

// keepSelection carries the user's choices over a fresh plan: a path still
// listed keeps its tick, and a path new to the list starts as
// initialSelection says.
export function keepSelection(previous: readonly CommitFile[], chosen: ReadonlySet<string>, files: readonly CommitFile[]): Set<string> {
  const known = new Set(previous.map((f) => f.path));
  const next = initialSelection(files.filter((f) => !known.has(f.path)));
  for (const f of files) if (known.has(f.path) && chosen.has(f.path)) next.add(f.path);
  return next;
}

// The checks the panel lists, in green once the plan clears them. Each
// names the codes of error.git.* that fail it.
export const SAVE_CHECKS = [
  { key: 'save.check.branch', fails: ['detached'] },
  { key: 'save.check.clean', fails: ['conflict', 'in_progress'] },
  { key: 'save.check.staging', fails: ['partially_staged'] },
  { key: 'save.check.signing', fails: ['signing_needs_input'] },
  { key: 'save.check.identity', fails: ['unverified_identity'] },
] as const;

// canSave says whether Save version may run: a plan with nothing blocking
// it, a file chosen and a description.
export function canSave(plan: CommitPlan | undefined, chosen: ReadonlySet<string>, message: string): boolean {
  return !!plan && !plan.blocked && !plan.problem && chosen.size > 0 && message.trim() !== '';
}

// isSaveShortcut is Cmd+Enter on macOS and Ctrl+Enter elsewhere; either
// works everywhere, as in most editors.
export function isSaveShortcut(e: Pick<KeyboardEvent, 'key' | 'metaKey' | 'ctrlKey' | 'isComposing'>): boolean {
  return e.key === 'Enter' && (e.metaKey || e.ctrlKey) && !e.isComposing;
}

// blockKey is the one sentence of a code of error.git.*.
export function blockKey(code: string): string {
  return `error.git.${code}`;
}

// PublishMode is what the publish panel offers for the clone's state.
export type PublishMode = 'publish' | 'publishNew' | 'update' | 'none';

// publishMode: unpublished versions publish; a branch with no upstream
// publishes after a confirmation; incoming versions come in with the
// fast-forward pull. Anything else (diverged, conflicts, unsaved work, a
// detached HEAD) is not the publish panel's.
export function publishMode(state: RepoState | undefined, detached: boolean): PublishMode {
  if (!state || detached || state.modified + state.untracked > 0 || state.status === 'conflict') return 'none';
  if (state.status === 'no upstream') return 'publishNew';
  if (state.ahead > 0 && state.behind === 0) return 'publish';
  if (state.behind > 0 && state.ahead === 0) return 'update';
  return 'none';
}
