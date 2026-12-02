<script lang="ts">
  // Publish and Bring in updates (#550). Publish sends the saved versions
  // to the published copy: hovering the button shows a ghost cloud where
  // the copy will reach, and clicking slides the cloud there and fills the
  // rings (160 + 320 ms). It only adds and never overwrites; Go fetches
  // first and refuses anything but a plain fast-forward. A branch with no
  // published copy asks first. Bring in updates is the clone's
  // fast-forward pull. With reduced motion every change is a 120 ms fade.
  import { get } from 'svelte/store';
  import { t } from '../i18n';
  import { blocked, themeStore } from '../stores';
  import { statusColor } from '../status';
  import { activeSession } from '../session/active';
  import { bridgeFor } from '../bridge';
  import { ro } from '../ro';
  import { gitTerms, GIT_TERM } from '../git-terms';
  import { reducedMotion } from '../motion';
  import ErrorExplanation from './ErrorExplanation.svelte';
  import type { ErrorActions } from '../explain';
  import type { PublishMode } from '../save';
  import type { RepoState, WriteProblem } from '../types';

  export let source: string;
  export let repo: string;
  export let state: RepoState;
  export let mode: Exclude<PublishMode, 'none'>;
  export let branch = '';
  export let onPull: () => void = () => {};
  export let accountKey: string | undefined = undefined;
  export let actions: ErrorActions = {};

  // The rings drawn: one per unpublished version, five at most.
  const MAX_RINGS = 5;
  let hovering = false;
  let phase: 'idle' | 'sliding' = 'idle';
  let confirming = false;
  let failure: WriteProblem | undefined;

  $: remote = $blocked('pushBranch');
  $: rings = Math.min(Math.max(state.ahead, 1), MAX_RINGS);
  $: ahead = statusColor('ahead', $themeStore);

  async function publish(setUpstream: boolean) {
    if (phase !== 'idle') return;
    const b = bridgeFor(get(activeSession));
    confirming = false;
    failure = undefined;
    phase = 'sliding';
    try {
      const result = await b.pushBranch(source, repo, setUpstream);
      if (result.problem?.code === 'git.no_upstream') {
        confirming = true;
      } else if (result.problem) {
        failure = result.problem;
      }
    } catch {
      failure = { code: 'git.unknown', hint: 'error.git.unknown' };
    }
    // A published branch leaves this panel when its status arrives; until
    // then, and after a failure, the cloud goes back.
    phase = 'idle';
  }
</script>

<div class="publish" class:reduced={$reducedMotion} style="--ahead:{ahead}">
  {#if mode === 'update'}
    <button type="button" class="action" use:ro={'pullRepo'} disabled={state.status === 'syncing'} on:click={onPull}>
      {$t('publish.update')}{#if $gitTerms}<span class="term" translate="no">{GIT_TERM.update}</span>{/if}
    </button>
  {:else}
    {#if mode === 'publish'}
      <!-- The rings are the versions only this clone has; the cloud is how far the published copy reaches. -->
      <div class="track" class:hover={hovering && phase === 'idle'} class:sliding={phase === 'sliding'} aria-hidden="true" style="--rings:{rings}">
        <svg class="cloud now" viewBox="0 0 24 24"><path d="M7 18h10a4 4 0 0 0 .5-7.97A6 6 0 0 0 6.2 9.1 4.5 4.5 0 0 0 7 18z" /></svg>
        {#each Array(rings) as _, i}
          <span class="ring" style="--i:{i}"></span>
        {/each}
        <svg class="cloud ghost" viewBox="0 0 24 24"><path d="M7 18h10a4 4 0 0 0 .5-7.97A6 6 0 0 0 6.2 9.1 4.5 4.5 0 0 0 7 18z" /></svg>
      </div>
    {:else}
      <p class="body">{$t('publish.newBody', { branch })}</p>
    {/if}
    <p class="body">{$t('publish.onlyAdds')}</p>
    {#if remote}
      <p class="locked"><svg class="lock" viewBox="0 0 24 24" aria-hidden="true"><rect x="5" y="11" width="14" height="9" rx="2" /><path d="M8 11V8a4 4 0 0 1 8 0v3" /></svg>{$t('history.menu.readOnlyHost')}</p>
    {/if}
    {#if confirming}
      <div class="confirm" role="group" aria-label={$t('publish.confirmTitle')}>
        <p class="body">{$t('publish.confirmBody', { branch })}</p>
        <div class="row">
          <button type="button" class="action" use:ro={'pushBranch'} on:click={() => publish(true)}>{$t('publish.confirm')}</button>
          <button type="button" class="quiet" on:click={() => (confirming = false)}>{$t('publish.cancel')}</button>
        </div>
      </div>
    {:else}
      <button type="button" class="action" use:ro={'pushBranch'} disabled={!remote && phase !== 'idle'}
        on:mouseenter={() => (hovering = true)} on:mouseleave={() => (hovering = false)}
        on:focus={() => (hovering = true)} on:blur={() => (hovering = false)}
        on:click={() => (mode === 'publishNew' ? (confirming = true) : publish(false))}>
        {phase === 'sliding' ? $t('publish.publishing') : mode === 'publishNew' ? $t('publish.newButton') : $t('publish.button', { n: state.ahead })}{#if $gitTerms}<span class="term" translate="no">{GIT_TERM.publish}</span>{/if}
      </button>
    {/if}
  {/if}
  {#if failure}
    <ErrorExplanation info={{ code: failure.code, detail: failure.detail }} {accountKey} {actions} />
  {/if}
</div>

<style>
  .publish { display: flex; flex-direction: column; align-items: flex-start; gap: 8px; margin-top: 10px; font-size: 12px; }
  .body { margin: 0; line-height: 1.5; color: var(--text-secondary); }
  .track { position: relative; display: flex; align-items: center; gap: 10px; height: 26px; padding-left: 26px; }
  .ring {
    width: 10px; height: 10px; border-radius: 50%; border: 2px solid var(--ahead); background: transparent;
    transition: background-color 160ms ease calc(320ms + var(--i) * 20ms);
  }
  .cloud { position: absolute; top: 4px; width: 18px; height: 18px; fill: none; stroke: var(--text-secondary); stroke-width: 1.8; stroke-linejoin: round; }
  .cloud.now { left: 0; transition: transform 320ms ease-in-out; }
  /* The ghost sits past the last ring, where the published copy will reach. */
  .cloud.ghost { left: calc(26px + var(--rings) * 20px); opacity: 0; stroke-dasharray: 2 2; transition: opacity 160ms ease; }
  .track.hover .cloud.ghost { opacity: 1; }
  .track.sliding .cloud.now { transform: translateX(calc(26px + var(--rings) * 20px)); }
  .track.sliding .ring { background: var(--ahead); }
  .reduced .cloud.now, .reduced .cloud.ghost { transition: opacity 120ms linear; }
  .reduced .ring { transition: background-color 120ms linear; }
  .reduced .track.sliding .cloud.now { transform: none; opacity: 0; }
  .reduced .track.sliding .cloud.ghost { opacity: 1; stroke-dasharray: none; }
  .action {
    background: var(--bg-card); color: var(--text-primary); border: 1px solid var(--border-hover); border-radius: 10px;
    padding: 6px 14px; font: inherit; font-weight: 600; cursor: pointer;
  }
  .action:hover:not(:disabled) { background: var(--bg-hover); }
  .action:disabled { opacity: 0.45; cursor: default; }
  .quiet { background: transparent; border: 1px solid transparent; border-radius: 10px; padding: 6px 10px; font: inherit; color: var(--text-secondary); cursor: pointer; }
  .confirm { display: flex; flex-direction: column; gap: 6px; }
  .row { display: flex; gap: 6px; flex-wrap: wrap; }
  .term { font-family: 'SF Mono', 'Cascadia Code', 'Consolas', monospace; font-size: 11px; font-weight: 400; margin-left: 6px; color: var(--text-dim); }
  .locked { display: flex; gap: 6px; align-items: flex-start; margin: 0; color: var(--text-secondary); line-height: 1.45; }
  .lock { width: 14px; height: 14px; flex: none; margin-top: 1px; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linejoin: round; }
</style>
