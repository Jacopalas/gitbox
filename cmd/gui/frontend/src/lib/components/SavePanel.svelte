<script lang="ts">
  // Save version (#550): the identity the version carries, the changed
  // files with a tick each (new files start unticked), a description and
  // the checks Gitbox runs before it saves, green once they pass. Save
  // version or Cmd/Ctrl+Enter commits. A check that fails locks the button
  // with one sentence; it never shakes and never turns red. Go checks
  // everything again inside the call.
  import { get } from 'svelte/store';
  import { t } from '../i18n';
  import { blocked, themeStore } from '../stores';
  import { statusColor } from '../status';
  import { activeSession } from '../session/active';
  import { bridgeFor } from '../bridge';
  import { ro } from '../ro';
  import { gitTerms, GIT_TERM } from '../git-terms';
  import { reducedMotion } from '../motion';
  import { historySignature } from '../history';
  import { SAVE_CHECKS, blockKey, canSave, initialSelection, isSaveShortcut, keepSelection } from '../save';
  import ErrorExplanation from './ErrorExplanation.svelte';
  import type { ErrorActions } from '../explain';
  import type { CommitFile, CommitPlan, RepoState, WriteProblem } from '../types';

  export let source: string;
  export let repo: string;
  export let state: RepoState;
  export let accountKey: string | undefined = undefined;
  export let actions: ErrorActions = {};
  // onSaved hears the new version's hash, so the graph can draw it joining.
  export let onSaved: (hash: string) => void = () => {};

  let plan: CommitPlan | undefined;
  let planFor = '';
  let chosen = new Set<string>();
  let message = '';
  let saving = false;
  let failure: WriteProblem | undefined;
  let request = 0;

  $: remote = $blocked('commitChanges');
  $: clone = `${source}/${repo}`;
  // The plan follows the clone's state: a status that changes the counts
  // reads it again, and the ticks the user set stay.
  $: if (!remote) void load(clone, historySignature(state));

  async function load(key: string, _signature: string) {
    const id = ++request;
    if (planFor !== key) {
      plan = undefined;
      chosen = new Set();
      message = '';
      failure = undefined;
      planFor = key;
    }
    const b = bridgeFor(get(activeSession));
    let next: CommitPlan;
    try {
      next = await b.getCommitPlan(source, repo);
    } catch {
      next = { account: '', name: '', email: '', branch: '', files: [], problem: { hint: 'error.git.unknown' } };
    }
    if (id !== request) return;
    const files = next.files ?? [];
    chosen = plan ? keepSelection(plan.files ?? [], chosen, files) : initialSelection(files);
    plan = { ...next, files };
  }

  function toggle(path: string) {
    const next = new Set(chosen);
    if (!next.delete(path)) next.add(path);
    chosen = next;
  }

  async function save() {
    if (saving || !plan || !canSave(plan, chosen, message)) return;
    const b = bridgeFor(get(activeSession));
    const paths = (plan.files ?? []).map((f) => f.path).filter((p) => chosen.has(p));
    saving = true;
    failure = undefined;
    try {
      const result = await b.commitChanges(source, repo, paths, message);
      if (result.problem) {
        failure = result.problem;
      } else {
        message = '';
        onSaved(result.hash ?? '');
      }
    } catch {
      failure = { code: 'git.unknown', hint: 'error.git.unknown' };
    } finally {
      saving = false;
    }
    void load(clone, historySignature(state));
  }

  function key(e: KeyboardEvent) {
    if (!isSaveShortcut(e)) return;
    e.preventDefault();
    void save();
  }

  const kindIcon = (kind: CommitFile['kind']) =>
    kind === 'deleted' ? '−' : kind === 'added' ? '+' : kind === 'renamed' ? '→' : kind === 'untracked' ? '?' : '~';
  const kindLabel = (kind: CommitFile['kind']) =>
    kind === 'deleted' ? 'detail.kindDeleted' : kind === 'added' ? 'detail.kindAdded' : kind === 'renamed' ? 'detail.kindRenamed'
      : kind === 'untracked' ? 'detail.untracked' : 'detail.kindChanged';
  const passes = (fails: readonly string[]) => !!plan && !plan.problem && !fails.includes(plan.blocked ?? '');
  $: ready = canSave(plan, chosen, message);
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions (Cmd/Ctrl+Enter saves from any field of the panel.) -->
<form class="save" class:reduced={$reducedMotion} aria-label={$t('save.title')} on:submit|preventDefault={save} on:keydown={key}>
  {#if remote}
    <p class="locked"><svg class="lock" viewBox="0 0 24 24" aria-hidden="true"><rect x="5" y="11" width="14" height="9" rx="2" /><path d="M8 11V8a4 4 0 0 1 8 0v3" /></svg>{$t('history.menu.readOnlyHost')}</p>
  {:else if !plan}
    <p class="note late-in">{$t('save.loading')}</p>
  {:else}
    <div class="who">
      <span class="avatar" aria-hidden="true">{(plan.name || '?').slice(0, 1).toUpperCase()}</span>
      <div class="who-text">
        <span class="who-label">{$t('save.identity')}</span>
        <span class="who-name" translate="no">{plan.name}</span>
        <span class="who-email" translate="no">{plan.email}</span>
      </div>
    </div>
    {#if (plan.files ?? []).length > 0}
      <fieldset class="files">
        <legend>{$t('save.files')}</legend>
        {#each plan.files ?? [] as file (file.path)}
          <label class="file" title={$t(kindLabel(file.kind))}>
            <input type="checkbox" checked={chosen.has(file.path)} disabled={!!plan.blocked || saving} on:change={() => toggle(file.path)} />
            <span class="kind" class:untracked={file.kind === 'untracked'} aria-hidden="true">{kindIcon(file.kind)}</span>
            <span class="path" translate="no">{file.origPath ? `${file.origPath} → ${file.path}` : file.path}</span>
          </label>
        {/each}
      </fieldset>
    {/if}
    <label class="message">
      <span>{$t('save.message')}</span>
      <textarea rows="3" bind:value={message} placeholder={$t('save.messagePlaceholder')} disabled={!!plan.blocked || saving}></textarea>
    </label>
    <ul class="checks" aria-label={$t('save.checks')}>
      {#each SAVE_CHECKS as check}
        <li class:ok={passes(check.fails)} style={passes(check.fails) ? `color:${statusColor('clean', $themeStore)}` : ''}>
          {#if passes(check.fails)}
            <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M5 12.5l4.5 4.5L19 7.5" /></svg>
          {:else}
            <svg class="lock" viewBox="0 0 24 24" aria-hidden="true"><rect x="5" y="11" width="14" height="9" rx="2" /><path d="M8 11V8a4 4 0 0 1 8 0v3" /></svg>
          {/if}
          {$t(check.key, { branch: plan.branch })}
        </li>
      {/each}
    </ul>
    {#if plan.problem}
      <ErrorExplanation info={{ code: plan.problem.code, detail: plan.problem.detail }} {accountKey} {actions} />
    {:else if plan.blocked}
      <p class="locked"><svg class="lock" viewBox="0 0 24 24" aria-hidden="true"><rect x="5" y="11" width="14" height="9" rx="2" /><path d="M8 11V8a4 4 0 0 1 8 0v3" /></svg>{$t(blockKey(plan.blocked))}</p>
    {/if}
    {#if failure}
      <ErrorExplanation info={{ code: failure.code, detail: failure.detail }} {accountKey} {actions} />
    {/if}
  {/if}
  <div class="save-row">
    <button type="submit" class="save-button" use:ro={'commitChanges'} disabled={!remote && (!ready || saving)}>
      {saving ? $t('save.saving') : $t('save.button')}{#if $gitTerms}<span class="term" translate="no">{GIT_TERM.save}</span>{/if}
    </button>
    <kbd class="shortcut">{$t('save.shortcut')}</kbd>
  </div>
</form>

<style>
  .save { display: flex; flex-direction: column; gap: 10px; margin-top: 10px; font-size: 12px; }
  .note { margin: 0; color: var(--text-muted); font-style: italic; }
  .who { display: flex; gap: 10px; align-items: center; border: 1px solid var(--border); border-radius: 12px; padding: 8px 10px; }
  .avatar {
    flex: none; width: 28px; height: 28px; border-radius: 50%; display: grid; place-items: center;
    background: var(--here); color: var(--bg-card); font-weight: 650;
  }
  .who-text { display: flex; flex-direction: column; min-width: 0; }
  .who-label { font-size: 11px; text-transform: uppercase; letter-spacing: 0.4px; color: var(--text-dim); }
  .who-name { font-weight: 600; color: var(--text-primary); }
  .who-email { color: var(--text-secondary); overflow-wrap: anywhere; }
  .files { border: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 2px; max-height: 180px; overflow-y: auto; }
  .files legend, .message span {
    padding: 0; margin-bottom: 4px; font-size: 11px; font-weight: 700; text-transform: uppercase; letter-spacing: 0.4px; color: var(--text-dim);
  }
  .file { display: flex; align-items: center; gap: 6px; min-width: 0; cursor: pointer; }
  .kind { width: 12px; text-align: center; font-weight: 700; color: var(--text-secondary); flex: none; }
  .kind.untracked { color: var(--text-dim); }
  .path { font-family: 'SF Mono', 'Cascadia Code', 'Consolas', monospace; font-size: 11px; color: var(--text-repo); overflow-wrap: anywhere; }
  .message { display: flex; flex-direction: column; }
  textarea {
    font: inherit; font-size: 13px; resize: vertical; border: 1px solid var(--border-hover); border-radius: 10px;
    padding: 6px 8px; background: var(--bg-base); color: var(--text-primary);
  }
  .checks { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 3px; color: var(--text-muted); }
  .checks li { display: flex; align-items: center; gap: 6px; }
  .checks svg { width: 14px; height: 14px; flex: none; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round; }
  .locked { display: flex; gap: 6px; align-items: flex-start; margin: 0; color: var(--text-secondary); line-height: 1.45; }
  .lock { width: 14px; height: 14px; flex: none; margin-top: 1px; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linejoin: round; }
  .save-row { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  .save-button {
    background: var(--here); color: var(--bg-card); border: 1px solid var(--here); border-radius: 10px;
    padding: 6px 14px; font: inherit; font-weight: 600; cursor: pointer; transition: opacity 160ms ease;
  }
  .save-button:disabled { opacity: 0.45; cursor: default; }
  .term { font-family: 'SF Mono', 'Cascadia Code', 'Consolas', monospace; font-size: 11px; font-weight: 400; margin-left: 6px; opacity: 0.8; }
  .shortcut { font: inherit; font-size: 11px; color: var(--text-dim); }
  .reduced .save-button { transition: opacity 120ms linear; }
</style>
