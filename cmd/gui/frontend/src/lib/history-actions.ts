// The actions of the History tab's menu (#549). They form a registry: the
// menu and the graph iterate it and know no action by name, so a later
// action, such as creating a branch, joins with one entry here. Each entry
// says which nodes it applies to, whether it changes the clone, the bridge
// calls it ends in, a preflight on the host that answers "available" or a
// reason, and its run. A mutating action whose calls the session refuses is
// locked with the read-only reason before any preflight; the bridge refuses
// the same calls (readonly.ts). It has no runtime imports, so
// history-actions.test.mjs can load it alone.
import type { Bridge, CallName } from './bridge';
import type { SwitchBlock, SwitchCheck, SwitchResult } from './types';

// The node a menu opens on: a commit, or a local or remote branch pill.
// branch is '' for a commit; a remote branch names its remote, as in
// "origin/main".
export type NodeKind = 'commit' | 'localBranch' | 'remoteBranch';
export interface HistoryNode { kind: NodeKind; hash: string; branch: string }

// A text of the catalog with its values; the menu translates it.
export interface Text { key: string; values?: Record<string, string | number> }

export type Availability = { available: true } | { available: false; reason: Text };

// What an action shows when it ends, with an optional follow-up such as
// Go back.
export interface ActionToast { text: Text; follow?: { label: Text; run: () => Promise<void> } }

// What an action runs with: the clone, the bridge of the session the menu
// opened in, and the toast of the tab.
export interface ActionContext {
  source: string;
  repo: string;
  calls: Pick<Bridge, 'previewSwitch' | 'switchBranch'>;
  toast(toast: ActionToast): void;
}

export interface HistoryAction {
  id: string;
  label(node: HistoryNode): Text;
  // The Git term beside the label while the Git terms toggle is on.
  term?: string;
  kinds: readonly NodeKind[];
  mutating: boolean;
  calls: readonly CallName[];
  preflight(node: HistoryNode, ctx: ActionContext): Promise<Availability>;
  run(node: HistoryNode, ctx: ActionContext): Promise<void>;
}

// ── Switch branch ──

const SWITCH_REASON: Record<Exclude<SwitchBlock, ''>, string> = {
  gone: 'history.switch.gone',
  current: 'history.switch.current',
  localExists: 'history.switch.localExists',
  worktree: 'history.switch.worktree',
  conflict: 'history.switch.conflict',
  inProgress: 'history.switch.inProgress',
  dirty: 'history.switch.dirty',
};

// switchAvailability turns the host's preflight into the menu's answer,
// with the one sentence that names the reason.
export function switchAvailability(check: SwitchCheck): Availability {
  if (!check.block) return { available: true };
  const key = SWITCH_REASON[check.block] ?? 'history.menu.unavailable';
  return { available: false, reason: { key, values: { branch: check.branch, folder: check.worktree ?? '', n: check.changes ?? 0 } } };
}

// reportSwitch shows what a switch did: a refusal with its reason, or the
// branch and how many files changed, with Go back to the branch before. Go
// back is the same guarded switch.
function reportSwitch(result: SwitchResult, ctx: ActionContext) {
  const answer = switchAvailability(result.check);
  if (!answer.available) {
    ctx.toast({ text: answer.reason });
    return;
  }
  const branch = result.check.branch;
  const text: Text = result.files >= 0
    ? { key: 'history.switch.done', values: { branch, n: result.files } }
    : { key: 'history.switch.doneUncounted', values: { branch } };
  const previous = result.previous;
  ctx.toast({
    text,
    follow: previous ? {
      label: { key: 'history.switch.goBack' },
      run: async () => reportSwitch(await ctx.calls.switchBranch(ctx.source, ctx.repo, previous, false), ctx),
    } : undefined,
  });
}

const switchBranch: HistoryAction = {
  id: 'switch',
  label: (node) => ({ key: 'history.switch.label', values: { branch: node.branch } }),
  term: 'switch',
  kinds: ['localBranch', 'remoteBranch'],
  mutating: true,
  calls: ['switchBranch'],
  async preflight(node, ctx) {
    return switchAvailability(await ctx.calls.previewSwitch(ctx.source, ctx.repo, node.branch, node.kind === 'remoteBranch'));
  },
  async run(node, ctx) {
    reportSwitch(await ctx.calls.switchBranch(ctx.source, ctx.repo, node.branch, node.kind === 'remoteBranch'), ctx);
  },
};

// ── The registry ──

const registry: HistoryAction[] = [switchBranch];

// actionsFor lists the actions that apply to a kind of node, in the
// registry's order.
export function actionsFor(kind: NodeKind): HistoryAction[] {
  return registry.filter((action) => action.kinds.includes(kind));
}

// registerHistoryAction adds an action and returns the function that takes
// it out again.
export function registerHistoryAction(action: HistoryAction): () => void {
  registry.push(action);
  return () => {
    const at = registry.indexOf(action);
    if (at >= 0) registry.splice(at, 1);
  };
}
