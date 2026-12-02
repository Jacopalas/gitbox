// The History tab of a clone (#548): its pages, its rows and the geometry
// of its graph. The loader lives in the session's shell, beside the open
// clone's details, so a page that arrives while another session is on
// screen lands in its own session and is there on the way back. Go lays
// out the lanes (pkg/git/graph.go); this file only places them.
import { writable } from 'svelte/store';
import { caughtIssue } from './explain';
import type { ErrorInfo } from './explain';
import type { GraphEdge, GraphRow, HistoryBranch, HistoryPage, RepoState } from './types';

// ── Loading ──

export interface HistoryState {
  // The clone the rows belong to ("" with none), and the state of the
  // clone they were read for (historySignature).
  source: string;
  repo: string;
  signature: string;
  phase: 'idle' | 'loading' | 'ready' | 'failed';
  rows: GraphRow[];
  branches: HistoryBranch[];
  head: string;
  headHash: string;
  upstream: string;
  upstreamHash: string;
  // The cursor of the next page; "" once the oldest commit is in.
  next: string;
  more: 'idle' | 'loading' | 'failed';
  problem?: ErrorInfo;
  moreProblem?: ErrorInfo;
}

const EMPTY: HistoryState = Object.freeze({
  source: '', repo: '', signature: '', phase: 'idle', rows: [], branches: [],
  head: '', headHash: '', upstream: '', upstreamHash: '', next: '', more: 'idle',
}) as HistoryState;

export type ReadHistory = (source: string, repo: string, cursor: string) => Promise<HistoryPage>;

// historySignature names the state of a clone the graph depends on. The
// status refresh runs often; the graph reloads only when this changes.
export function historySignature(state: RepoState | undefined): string {
  if (!state) return '';
  return [state.status, state.branch ?? '', state.ahead, state.behind, state.modified, state.untracked].join('|');
}

export type HistoryLoader = ReturnType<typeof createHistoryLoader>;

// createHistoryLoader keeps the history of the open clone. Every answer
// that arrives after the clone closed, another clone opened or the first
// page reloaded is dropped.
export function createHistoryLoader(read: ReadHistory) {
  const store = writable<HistoryState>(EMPTY);
  let current = EMPTY;
  store.subscribe((s) => { current = s; });
  let generation = 0;

  async function first(source: string, repo: string, signature: string) {
    const request = ++generation;
    store.set({ ...EMPTY, source, repo, signature, phase: 'loading' });
    try {
      const page = await read(source, repo, '');
      if (request !== generation) return;
      store.set({
        ...EMPTY, source, repo, signature, phase: 'ready',
        rows: page.rows ?? [], branches: page.branches ?? [],
        head: page.head ?? '', headHash: page.headHash ?? '',
        upstream: page.upstream ?? '', upstreamHash: page.upstreamHash ?? '',
        next: page.next ?? '',
      });
    } catch (error) {
      if (request !== generation) return;
      store.set({ ...EMPTY, source, repo, signature, phase: 'failed', problem: caughtIssue(error) });
    }
  }

  return {
    subscribe: store.subscribe,
    // show reads the clone's first page, unless the rows on hand were read
    // for the same clone in the same state.
    show(source: string, repo: string, signature: string) {
      if (current.phase !== 'idle' && current.source === source && current.repo === repo && current.signature === signature) return;
      void first(source, repo, signature);
    },
    // retry reads the first page again after it failed.
    retry() {
      if (current.phase === 'failed') void first(current.source, current.repo, current.signature);
    },
    // more appends the next page of older history.
    async more() {
      if (current.phase !== 'ready' || !current.next || current.more === 'loading') return;
      const request = generation;
      const { source, repo, next } = current;
      store.update((s) => ({ ...s, more: 'loading', moreProblem: undefined }));
      try {
        const page = await read(source, repo, next);
        if (request !== generation) return;
        store.update((s) => ({ ...s, rows: s.rows.concat(page.rows ?? []), next: page.next ?? '', more: 'idle' }));
      } catch (error) {
        if (request !== generation) return;
        store.update((s) => ({ ...s, more: 'failed', moreProblem: caughtIssue(error) }));
      }
    },
    // close forgets the clone's history and drops what is still on its way.
    close() {
      generation++;
      store.set(EMPTY);
    },
  };
}

// ── Rows ──

// A row of the list: a commit, or the "Unsaved changes" node above the
// commit HEAD names. lanes are the lanes that cross the unsaved row: the
// ones open above HEAD's commit.
export type HistoryItem =
  | { kind: 'commit'; row: GraphRow; here: boolean; unsavedAbove: boolean }
  | { kind: 'unsaved'; lane: number; lanes: number[] };

export function historyItems(rows: GraphRow[], headHash: string, dirty: boolean): HistoryItem[] {
  const items: HistoryItem[] = [];
  for (const row of rows) {
    const here = !!headHash && row.hash === headHash;
    if (here && dirty) {
      const lanes = (row.edges ?? []).filter((e) => e.kind !== 'out').map((e) => e.from);
      items.push({ kind: 'unsaved', lane: row.lane, lanes });
    }
    items.push({ kind: 'commit', row, here, unsavedAbove: here && dirty });
  }
  return items;
}

// A branch label of a commit. current is the checked-out branch; upstream
// is the branch it tracks, which carries the cloud mark.
export interface BranchLabel { name: string; remote: boolean; current: boolean; upstream: boolean }

export function labelsByCommit(branches: HistoryBranch[], head: string, upstream: string): Map<string, BranchLabel[]> {
  const byHash = new Map<string, BranchLabel[]>();
  for (const b of branches) {
    const label = { name: b.name, remote: b.remote, current: !b.remote && b.name === head, upstream: !!upstream && b.name === upstream };
    byHash.set(b.hash, [...(byHash.get(b.hash) ?? []), label]);
  }
  const rank = (l: BranchLabel) => (l.current ? 0 : l.upstream ? 1 : l.remote ? 3 : 2);
  for (const labels of byHash.values()) labels.sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));
  return byHash;
}

// ── Geometry ──

export const ROW_HEIGHT = 44;
export const LANE_WIDTH = 14;
// The gutter shows at most this many lanes; a history with more (git/git
// keeps dozens open) clips the rest rather than push the text away.
export const MAX_LANES = 12;
const GUTTER_PAD = 8;
const OVERSCAN = 8;
// The height a list without a measured one draws for: a window still
// laying out.
const FALLBACK_HEIGHT = 24 * ROW_HEIGHT;

export function laneX(lane: number): number {
  return GUTTER_PAD + lane * LANE_WIDTH + LANE_WIDTH / 2;
}

// gutterLanes is how many lanes the gutter is wide for these rows.
export function gutterLanes(rows: GraphRow[]): number {
  let width = 1;
  for (const row of rows) {
    width = Math.max(width, row.lane + 1);
    for (const e of row.edges ?? []) width = Math.max(width, e.from + 1, e.to + 1);
  }
  return Math.min(width, MAX_LANES);
}

export function gutterWidth(lanes: number): number {
  return GUTTER_PAD * 2 + lanes * LANE_WIDTH;
}

// edgePath is the SVG path of one edge: a straight line within a lane, and
// a smooth S-curve between two lanes.
export function edgePath(e: Pick<GraphEdge, 'from' | 'to' | 'kind'>): string {
  const mid = ROW_HEIGHT / 2;
  const [y0, y1] = e.kind === 'pass' ? [0, ROW_HEIGHT] : e.kind === 'in' ? [0, mid] : [mid, ROW_HEIGHT];
  const x0 = laneX(e.from);
  const x1 = laneX(e.to);
  if (x0 === x1) return `M${x0} ${y0}V${y1}`;
  const ym = (y0 + y1) / 2;
  return `M${x0} ${y0}C${x0} ${ym} ${x1} ${ym} ${x1} ${y1}`;
}

// visibleRange is the slice of rows the list draws: the ones on screen and
// a few on each side.
export function visibleRange(scrollTop: number, height: number, count: number): [number, number] {
  if (height <= 0) height = FALLBACK_HEIGHT;
  const start = Math.max(0, Math.floor(scrollTop / ROW_HEIGHT) - OVERSCAN);
  const end = Math.min(count, Math.ceil((scrollTop + height) / ROW_HEIGHT) + OVERSCAN);
  return [start, Math.max(start, end)];
}

// ── The side panel ──

// The one thing the side panel says about the clone's state, in the order
// it matters. Saving and publishing come with the commit and push task;
// for now the panel explains.
export type NextStep = 'conflict' | 'unsaved' | 'detached' | 'diverged' | 'unpublished' | 'incoming' | 'noUpstream' | 'upToDate' | 'unknown';

export function nextStep(state: RepoState | undefined, detached: boolean): NextStep {
  if (!state) return 'unknown';
  if (state.status === 'conflict') return 'conflict';
  if (state.modified + state.untracked > 0) return 'unsaved';
  if (detached) return 'detached';
  if (state.ahead > 0 && state.behind > 0) return 'diverged';
  if (state.ahead > 0) return 'unpublished';
  if (state.behind > 0) return 'incoming';
  if (state.status === 'no upstream') return 'noUpstream';
  if (state.status === 'clean') return 'upToDate';
  return 'unknown';
}

// The status colour (lib/status.ts) each step shares with the clone list.
export const STEP_COLOR: Record<NextStep, string> = {
  conflict: 'conflict', unsaved: 'dirty', detached: 'no upstream', diverged: 'diverged',
  unpublished: 'ahead', incoming: 'behind', noUpstream: 'no upstream', upToDate: 'clean', unknown: 'unknown',
};

export function shortHash(hash: string): string {
  return hash.slice(0, 7);
}
