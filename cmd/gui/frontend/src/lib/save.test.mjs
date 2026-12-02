import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readFile } from 'node:fs/promises';
import ts from 'typescript';

const source = await readFile(new URL('./save.ts', import.meta.url), 'utf8');
const { outputText } = ts.transpileModule(source, { compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ES2022 } });
const save = await import(`data:text/javascript;base64,${Buffer.from(outputText).toString('base64')}`);

const files = [
  { path: 'a.txt', kind: 'modified' }, { path: 'b.txt', kind: 'deleted' }, { path: 'new.txt', kind: 'untracked' },
  { path: 'c.txt', origPath: 'old.txt', kind: 'renamed' },
];

test('new files start unticked and every other change ticked (#550)', () => {
  assert.deepEqual([...save.initialSelection(files)].sort(), ['a.txt', 'b.txt', 'c.txt']);
});

test('a fresh plan keeps the user\'s ticks and starts new paths as at first', () => {
  const chosen = new Set(['new.txt']); // a.txt unticked, new.txt ticked by hand
  const next = save.keepSelection(files, chosen, [...files, { path: 'later.txt', kind: 'untracked' }, { path: 'd.txt', kind: 'modified' }]);
  assert.deepEqual([...next].sort(), ['d.txt', 'new.txt']);
  assert.deepEqual([...save.keepSelection(files, new Set(['a.txt']), [{ path: 'b.txt', kind: 'deleted' }])], []);
});

test('Save version needs a clear plan, a file and a description', () => {
  const plan = { account: 'a', name: 'A', email: 'a@e', branch: 'main', files };
  assert.equal(save.canSave(plan, new Set(['a.txt']), 'Fix'), true);
  assert.equal(save.canSave(plan, new Set(), 'Fix'), false);
  assert.equal(save.canSave(plan, new Set(['a.txt']), ' \n '), false);
  assert.equal(save.canSave({ ...plan, blocked: 'detached' }, new Set(['a.txt']), 'Fix'), false);
  assert.equal(save.canSave({ ...plan, problem: { code: 'git.unknown' } }, new Set(['a.txt']), 'Fix'), false);
  assert.equal(save.canSave(undefined, new Set(['a.txt']), 'Fix'), false);
});

test('Cmd+Enter and Ctrl+Enter save; Enter alone and a composition do not', () => {
  const key = (extra) => ({ key: 'Enter', metaKey: false, ctrlKey: false, isComposing: false, ...extra });
  assert.equal(save.isSaveShortcut(key({ metaKey: true })), true);
  assert.equal(save.isSaveShortcut(key({ ctrlKey: true })), true);
  assert.equal(save.isSaveShortcut(key({})), false);
  assert.equal(save.isSaveShortcut(key({ ctrlKey: true, isComposing: true })), false);
  assert.equal(save.isSaveShortcut({ key: 'a', metaKey: true, ctrlKey: false, isComposing: false }), false);
});

test('the publish panel offers only the happy path', () => {
  const state = (extra) => ({ status: 'clean', progress: 0, ahead: 0, behind: 0, modified: 0, untracked: 0, ...extra });
  assert.equal(save.publishMode(state({ status: 'ahead', ahead: 2 }), false), 'publish');
  assert.equal(save.publishMode(state({ status: 'no upstream' }), false), 'publishNew');
  assert.equal(save.publishMode(state({ status: 'behind', behind: 1 }), false), 'update');
  assert.equal(save.publishMode(state({ status: 'diverged', ahead: 1, behind: 1 }), false), 'none');
  assert.equal(save.publishMode(state({ status: 'dirty', ahead: 1, modified: 1 }), false), 'none');
  assert.equal(save.publishMode(state({ status: 'ahead', ahead: 1 }), true), 'none');
  assert.equal(save.publishMode(state({}), false), 'none');
});

test('a blocking code reads as its catalog sentence', () => {
  assert.equal(save.blockKey('detached'), 'error.git.detached');
});
