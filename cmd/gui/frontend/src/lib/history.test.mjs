import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readFile } from 'node:fs/promises';
import ts from 'typescript';
import { get } from 'svelte/store';

// The History tab's loader and geometry (#548): lib/history.ts.
const compile = async (name) => ts.transpileModule(await readFile(new URL(name, import.meta.url), 'utf8'),
  { compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ES2022 } }).outputText;
const dataURL = (text) => `data:text/javascript;base64,${Buffer.from(text).toString('base64')}`;
const source = (await compile('./history.ts'))
  .replace("'./explain'", JSON.stringify(dataURL(await compile('./explain.ts'))))
  .replace("'svelte/store'", JSON.stringify(import.meta.resolve('svelte/store')));
const history = await import(dataURL(source));
const {
  createHistoryLoader, historySignature, historyItems, labelsByCommit, edgePath, laneX, gutterLanes,
  visibleRange, nextStep, ROW_HEIGHT, MAX_LANES,
} = history;

const row = (hash, lane = 0, edges = [], extra = {}) => ({ hash, parents: [], author: 'A', time: 1, subject: hash, lane, edges, ...extra });
const page = (hashes, next = '') => ({ rows: hashes.map((h) => row(h)), branches: [{ name: 'main', remote: false, hash: hashes[0] }], head: 'main', headHash: hashes[0], next });

function pendingLoader() {
  const requests = [];
  const loader = createHistoryLoader((source, repo, cursor) => new Promise((resolve, reject) => {
    requests.push({ source, repo, cursor, resolve, reject });
  }));
  return { loader, requests };
}
const settle = () => new Promise((resolve) => setTimeout(resolve, 0));

test('the first page, then older history on request, from the cursor the page gave', async () => {
  const { loader, requests } = pendingLoader();
  loader.show('acct', 'team/repo', 'sig');
  assert.equal(get(loader).phase, 'loading');
  requests[0].resolve(page(['c3', 'c2'], 'cursor-2'));
  await settle();
  assert.deepEqual(get(loader).rows.map((r) => r.hash), ['c3', 'c2']);
  assert.equal(get(loader).headHash, 'c3');

  void loader.more();
  void loader.more(); // a second click while the page loads asks once
  assert.equal(requests.length, 2);
  assert.deepEqual([requests[1].source, requests[1].repo, requests[1].cursor], ['acct', 'team/repo', 'cursor-2']);
  requests[1].resolve({ rows: [row('c1')], next: '' });
  await settle();
  assert.deepEqual(get(loader).rows.map((r) => r.hash), ['c3', 'c2', 'c1']);
  assert.equal(get(loader).next, '');
  await loader.more();
  assert.equal(requests.length, 2, 'no page after the oldest');
});

test('showing the same clone in the same state keeps the rows; a new state reloads them', async () => {
  const { loader, requests } = pendingLoader();
  loader.show('acct', 'repo', 'clean|main|0|0|0|0');
  requests[0].resolve(page(['a'], 'more'));
  await settle();
  void loader.more();
  requests[1].resolve({ rows: [row('b')], next: '' });
  await settle();
  loader.show('acct', 'repo', 'clean|main|0|0|0|0');
  assert.equal(requests.length, 2, 'the tab came back: nothing to read');
  assert.deepEqual(get(loader).rows.map((r) => r.hash), ['a', 'b']);
  loader.show('acct', 'repo', 'ahead|main|1|0|0|0');
  assert.equal(requests.length, 3);
  assert.equal(requests[2].cursor, '');
});

test('a page that arrives after another clone opened, or after the clone closed, is dropped', async () => {
  const { loader, requests } = pendingLoader();
  loader.show('acct', 'first', 's');
  loader.show('acct', 'second', 's');
  requests[0].resolve(page(['stale']));
  requests[1].resolve(page(['fresh'], 'next'));
  await settle();
  assert.equal(get(loader).repo, 'second');
  assert.deepEqual(get(loader).rows.map((r) => r.hash), ['fresh']);

  void loader.more();
  loader.close();
  requests[2].resolve({ rows: [row('late')], next: '' });
  await settle();
  assert.equal(get(loader).phase, 'idle');
  assert.deepEqual(get(loader).rows, []);

  loader.show('acct', 'second', 's');
  void loader.more(); // the reload is still in flight: no older page yet
  assert.equal(requests.length, 4);
  requests[3].resolve(page(['again'], 'n2'));
  await settle();
  void loader.more();
  loader.show('acct', 'second', 'changed');
  requests[4].resolve({ rows: [row('old-page')], next: '' });
  requests[5].resolve(page(['reloaded']));
  await settle();
  assert.deepEqual(get(loader).rows.map((r) => r.hash), ['reloaded'], 'an older page of the previous read is dropped');
});

test('a failed read keeps its explanation until a retry', async () => {
  const { loader, requests } = pendingLoader();
  loader.show('acct', 'repo', 's');
  requests[0].reject(new Error('git log: not_a_repo'));
  await settle();
  assert.equal(get(loader).phase, 'failed');
  assert.ok(get(loader).problem);
  loader.show('acct', 'repo', 's');
  assert.equal(requests.length, 1, 'the tab coming back does not retry by itself');
  loader.retry();
  requests[1].resolve(page(['ok']));
  await settle();
  assert.equal(get(loader).phase, 'ready');

  requests.length = 0;
  const failing = createHistoryLoader(async (_s, _r, cursor) => { if (cursor) throw new Error('boom'); return page(['x'], 'c'); });
  failing.show('a', 'b', 's');
  await settle();
  await failing.more();
  assert.equal(get(failing).more, 'failed');
  assert.deepEqual(get(failing).rows.map((r) => r.hash), ['x'], 'the rows already read stay');
});

test('the signature follows what the graph shows', () => {
  const state = { status: 'clean', branch: 'main', ahead: 0, behind: 0, modified: 0, untracked: 0, progress: 0 };
  assert.equal(historySignature({ ...state, progress: 50 }), historySignature(state));
  for (const change of [{ status: 'dirty' }, { branch: 'other' }, { ahead: 1 }, { behind: 1 }, { modified: 1 }, { untracked: 2 }]) {
    assert.notEqual(historySignature({ ...state, ...change }), historySignature(state), JSON.stringify(change));
  }
});

test('the unsaved node sits above the commit HEAD names, with the lanes that cross it', () => {
  const rows = [
    row('tip', 1, [{ from: 0, to: 0, kind: 'pass' }, { from: 1, to: 1, kind: 'out' }]),
    row('head', 0, [{ from: 0, to: 0, kind: 'in' }, { from: 1, to: 1, kind: 'pass' }, { from: 0, to: 0, kind: 'out' }]),
  ];
  const items = historyItems(rows, 'head', true);
  assert.deepEqual(items.map((i) => i.kind === 'unsaved' ? 'unsaved' : i.row.hash), ['tip', 'unsaved', 'head']);
  assert.deepEqual(items[1], { kind: 'unsaved', lane: 0, lanes: [0, 1] });
  assert.equal(items[2].here, true);
  assert.equal(items[2].unsavedAbove, true);
  assert.deepEqual(historyItems(rows, 'head', false).map((i) => i.kind), ['commit', 'commit']);
  assert.deepEqual(historyItems(rows, '', true).map((i) => i.kind), ['commit', 'commit'], 'no HEAD, no node');
});

test('branch labels: the current branch first, then its upstream, local and remote ones', () => {
  const labels = labelsByCommit([
    { name: 'origin/zeta', remote: true, hash: 'x' },
    { name: 'origin/main', remote: true, hash: 'x' },
    { name: 'feature', remote: false, hash: 'x' },
    { name: 'main', remote: false, hash: 'x' },
    { name: 'other', remote: false, hash: 'y' },
  ], 'main', 'origin/main');
  assert.deepEqual(labels.get('x').map((l) => l.name), ['main', 'origin/main', 'feature', 'origin/zeta']);
  assert.equal(labels.get('x')[0].current, true);
  assert.equal(labels.get('x')[1].upstream, true);
  assert.equal(labels.get('y')[0].current, false);
});

test('edges are straight within a lane and smooth curves between lanes', () => {
  assert.equal(edgePath({ from: 1, to: 1, kind: 'pass' }), `M${laneX(1)} 0V${ROW_HEIGHT}`);
  assert.equal(edgePath({ from: 0, to: 0, kind: 'in' }), `M${laneX(0)} 0V${ROW_HEIGHT / 2}`);
  assert.equal(edgePath({ from: 2, to: 2, kind: 'out' }), `M${laneX(2)} ${ROW_HEIGHT / 2}V${ROW_HEIGHT}`);
  const curve = edgePath({ from: 0, to: 2, kind: 'out' });
  assert.match(curve, /^M\S+ 22C/);
  assert.ok(curve.endsWith(`${laneX(2)} ${ROW_HEIGHT}`));
  assert.ok(laneX(1) > laneX(0));
});

test('the gutter is as wide as the widest row, up to its cap', () => {
  assert.equal(gutterLanes([]), 1);
  assert.equal(gutterLanes([row('a', 2), row('b', 0, [{ from: 0, to: 4, kind: 'out' }])]), 5);
  assert.equal(gutterLanes([row('wide', 60)]), MAX_LANES);
});

test('the list draws only the rows near the screen', () => {
  assert.deepEqual(visibleRange(0, 440, 5000), [0, 18]);
  const [start, end] = visibleRange(ROW_HEIGHT * 2000, 440, 5000);
  assert.ok(start <= 2000 && start >= 1990 && end >= 2010 && end <= 2020, `${start}-${end}`);
  assert.deepEqual(visibleRange(ROW_HEIGHT * 4999, 440, 5000).at(-1), 5000);
  assert.deepEqual(visibleRange(0, 0, 5000), [0, 32], 'a list not laid out yet draws a first screen');
});

test('the side panel names the one step that fits the state', () => {
  const s = (status, extra = {}) => ({ status, ahead: 0, behind: 0, modified: 0, untracked: 0, progress: 0, ...extra });
  assert.equal(nextStep(s('clean'), false), 'upToDate');
  assert.equal(nextStep(s('dirty', { modified: 2, ahead: 1 }), false), 'unsaved');
  assert.equal(nextStep(s('conflict', { modified: 1 }), false), 'conflict');
  assert.equal(nextStep(s('ahead', { ahead: 2 }), false), 'unpublished');
  assert.equal(nextStep(s('behind', { behind: 3 }), false), 'incoming');
  assert.equal(nextStep(s('diverged', { ahead: 1, behind: 1 }), false), 'diverged');
  assert.equal(nextStep(s('clean'), true), 'detached');
  assert.equal(nextStep(s('no upstream'), false), 'noUpstream');
  assert.equal(nextStep(undefined, false), 'unknown');
});
