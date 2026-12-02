import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readFile } from 'node:fs/promises';
import ts from 'typescript';

// The History tab's action registry (#549): what each switch preflight
// answer says, what a switch reports, and that the registry's mutating
// marks agree with the Go classification.
const source = await readFile(new URL('./history-actions.ts', import.meta.url), 'utf8');
const { outputText } = ts.transpileModule(source, { compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ES2022 } });
const load = () => import(`data:text/javascript;base64,${Buffer.from(outputText).toString('base64')}#${Math.random()}`);
const actions = await load();

const local = { kind: 'localBranch', hash: 'b'.repeat(40), branch: 'feature' };
const remote = { kind: 'remoteBranch', hash: 'd'.repeat(40), branch: 'origin/topic' };

test('each preflight answer names its reason in one sentence', () => {
  assert.deepEqual(actions.switchAvailability({ branch: 'feature' }), { available: true });
  const reason = (check) => actions.switchAvailability({ branch: 'feature', ...check }).reason;
  assert.equal(reason({ block: 'gone' }).key, 'history.switch.gone');
  assert.equal(reason({ block: 'current' }).key, 'history.switch.current');
  assert.equal(reason({ block: 'conflict' }).key, 'history.switch.conflict');
  assert.equal(reason({ block: 'inProgress' }).key, 'history.switch.inProgress');
  assert.deepEqual(reason({ block: 'dirty', changes: 3 }), { key: 'history.switch.dirty', values: { branch: 'feature', folder: '', n: 3 } });
  assert.deepEqual(reason({ block: 'worktree', worktree: '/work/linked' }).values.folder, '/work/linked');
  assert.deepEqual(reason({ block: 'localExists' }).values.branch, 'feature');
  // A reason this window does not know yet still locks the entry.
  assert.equal(reason({ block: 'somethingNew' }).key, 'history.menu.unavailable');
});

test('switch applies to branches, changes the clone and ends in switchBranch', () => {
  assert.deepEqual(actions.actionsFor('commit').map((a) => a.id), []);
  for (const kind of ['localBranch', 'remoteBranch']) {
    const [action, ...rest] = actions.actionsFor(kind);
    assert.equal(rest.length, 0);
    assert.equal(action.id, 'switch');
    assert.equal(action.mutating, true);
    assert.deepEqual(action.calls, ['switchBranch']);
    assert.deepEqual(action.label(local), { key: 'history.switch.label', values: { branch: 'feature' } });
  }
});

// fakeContext answers the switch calls in order and records them and the
// toasts.
function fakeContext(answers) {
  const calls = [];
  const toasts = [];
  return {
    calls, toasts,
    ctx: {
      source: 'acct', repo: 'org/repo', toast: (t) => toasts.push(t),
      calls: {
        previewSwitch: async (...args) => { calls.push(['previewSwitch', ...args]); return answers.shift(); },
        switchBranch: async (...args) => { calls.push(['switchBranch', ...args]); return answers.shift(); },
      },
    },
  };
}

test('a switch reports the files that changed and goes back through the same switch', async () => {
  const [action] = actions.actionsFor('remoteBranch');
  const { ctx, calls, toasts } = fakeContext([
    { branch: 'topic' },
    { check: { branch: 'topic' }, previous: 'main', files: 2 },
    { check: { branch: 'main' }, previous: 'topic', files: 2 },
  ]);
  assert.deepEqual(await action.preflight(remote, ctx), { available: true });
  await action.run(remote, ctx);
  assert.deepEqual(toasts[0].text, { key: 'history.switch.done', values: { branch: 'topic', n: 2 } });
  assert.deepEqual(toasts[0].follow.label, { key: 'history.switch.goBack' });
  await toasts[0].follow.run();
  assert.deepEqual(calls, [
    ['previewSwitch', 'acct', 'org/repo', 'origin/topic', true],
    ['switchBranch', 'acct', 'org/repo', 'origin/topic', true],
    ['switchBranch', 'acct', 'org/repo', 'main', false],
  ]);
  assert.deepEqual(toasts[1].text, { key: 'history.switch.done', values: { branch: 'main', n: 2 } });
});

test('a refused switch shows its reason, and a switch from a detached HEAD has no Go back', async () => {
  const [action] = actions.actionsFor('localBranch');
  const { ctx, toasts } = fakeContext([
    { check: { block: 'dirty', branch: 'feature', changes: 1 }, files: 0 },
    { check: { branch: 'feature' }, files: -1 },
  ]);
  await action.run(local, ctx);
  assert.equal(toasts[0].text.key, 'history.switch.dirty');
  assert.equal(toasts[0].follow, undefined);
  await action.run(local, ctx);
  assert.deepEqual(toasts[1].text, { key: 'history.switch.doneUncounted', values: { branch: 'feature' } });
  assert.equal(toasts[1].follow, undefined);
});

test('a registered action joins the menus of its kinds and leaves again', async () => {
  const fresh = await load();
  const extra = { id: 'extra', label: () => ({ key: 'x' }), kinds: ['commit'], mutating: false, calls: [], preflight: async () => ({ available: true }), run: async () => {} };
  const remove = fresh.registerHistoryAction(extra);
  assert.deepEqual(fresh.actionsFor('commit').map((a) => a.id), ['extra']);
  assert.deepEqual(fresh.actionsFor('localBranch').map((a) => a.id), ['switch']);
  remove();
  assert.deepEqual(fresh.actionsFor('commit'), []);
});

test('every mutating action ends only in calls Go classifies as mutating', async () => {
  const classification = await readFile(new URL('../../../classification.go', import.meta.url), 'utf8');
  const lower = (name) => name[0].toLowerCase() + name.slice(1);
  const rows = new Map([...classification.matchAll(/^\t"(\w+)":\s+\{class\w+, "[^"]*", (true|false)\},/gm)].map((m) => [lower(m[1]), m[2] === 'true']));
  assert.ok(rows.size > 100, `only ${rows.size} classified methods found`);
  for (const kind of ['commit', 'localBranch', 'remoteBranch']) {
    for (const action of actions.actionsFor(kind)) {
      for (const call of action.calls) {
        assert.ok(rows.has(call), `${action.id} ends in ${call}, which Go does not classify`);
        assert.equal(rows.get(call), action.mutating, `${action.id} is marked mutating=${action.mutating} but ${call} is not`);
      }
    }
  }
});
