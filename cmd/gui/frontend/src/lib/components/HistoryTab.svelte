<script lang="ts">
  // The History tab of a clone (#548): its history as a calm vertical
  // graph. Only the rows on screen are drawn, so thousands of loaded
  // commits scroll like a few. The side panel names the clone's state and
  // its next step, and offers it (#550): Save version, Publish or Bring in
  // updates. A branch pill, clicked or right-clicked, and a commit,
  // right-clicked, open the menu of the action registry (HistoryActions,
  // #549).
  import { onMount } from 'svelte';
  import { t, languageStore } from '../i18n';
  import { themeStore } from '../stores';
  import { statusColor, detailLocked } from '../status';
  import { gitTerms, setGitTerms, GIT_TERM } from '../git-terms';
  import { reducedMotion } from '../motion';
  import ErrorExplanation from './ErrorExplanation.svelte';
  import HistoryActions, { contextMenu } from './HistoryActions.svelte';
  import type { HistoryNode } from '../history-actions';
  import SavePanel from './SavePanel.svelte';
  import PublishPanel from './PublishPanel.svelte';
  import { publishMode } from '../save';
  import type { ErrorActions } from '../explain';
  import type { RepoState } from '../types';
  import {
    ROW_HEIGHT, edgePath, gutterLanes, gutterWidth, historyItems, historySignature, labelsByCommit, laneX,
    nextStep, shortHash, visibleRange, STEP_COLOR,
  } from '../history';
  import type { HistoryItem, HistoryLoader, NextStep } from '../history';

  export let history: HistoryLoader;
  export let source: string;
  export let repo: string;
  export let state: RepoState;
  export let accountKey: string | undefined = undefined;
  export let actions: ErrorActions = {};
  // onPull is the clone's fast-forward pull, behind Bring in updates.
  export let onPull: () => void = () => {};
  // joined is the version Save version just made: its node joins the line.
  let joined = '';

  // The graph reloads only when the clone's state changes, and not while a
  // pull or a clone holds it.
  $: if (!detailLocked(state.status)) history.show(source, repo, historySignature(state));

  const STEP_TEXT: Record<NextStep, { title: string; body: string }> = {
    upToDate: { title: 'history.step.upToDate.title', body: 'history.step.upToDate.body' },
    unsaved: { title: 'history.step.unsaved.title', body: 'history.step.unsaved.body' },
    unpublished: { title: 'history.step.unpublished.title', body: 'history.step.unpublished.body' },
    incoming: { title: 'history.step.incoming.title', body: 'history.step.incoming.body' },
    diverged: { title: 'history.step.diverged.title', body: 'history.step.diverged.body' },
    conflict: { title: 'history.step.conflict.title', body: 'history.step.conflict.body' },
    detached: { title: 'history.step.detached.title', body: 'history.step.detached.body' },
    noUpstream: { title: 'history.step.noUpstream.title', body: 'history.step.noUpstream.body' },
    unknown: { title: 'history.step.unknown.title', body: 'history.step.unknown.body' },
  };
  const STEP_TERM: Partial<Record<NextStep, string>> = {
    unsaved: GIT_TERM.unsaved, unpublished: GIT_TERM.unpublished, incoming: GIT_TERM.incoming, diverged: GIT_TERM.diverged,
    conflict: GIT_TERM.conflict, detached: GIT_TERM.detached, noUpstream: GIT_TERM.noUpstream,
  };

  $: dirtyCount = state.modified + state.untracked;
  $: detached = $history.phase === 'ready' && !$history.head && !!$history.headHash;
  $: step = nextStep(state, detached);
  $: mode = publishMode(state, detached);
  $: stepCount = step === 'unsaved' ? dirtyCount : step === 'unpublished' ? state.ahead : state.behind;

  $: sc = (s: string) => statusColor(s, $themeStore);
  $: items = historyItems($history.rows, $history.headHash, dirtyCount > 0);
  $: lanes = gutterLanes($history.rows);
  $: gw = gutterWidth(lanes);
  $: labels = labelsByCommit($history.branches, $history.head, $history.upstream);
  $: dates = new Intl.DateTimeFormat($languageStore, { dateStyle: 'medium' });

  // The list draws the rows between start and end. Its height is read on
  // scroll, on a window resize and, where the webview has ResizeObserver,
  // whenever the list itself changes height (the panel under it grows).
  let scroller: HTMLElement | undefined;
  let viewport = 0;
  let scrollTop = 0;
  function measure() {
    viewport = scroller?.clientHeight ?? 0;
    scrollTop = scroller?.scrollTop ?? 0;
  }
  onMount(() => {
    measure();
    if (typeof ResizeObserver === 'undefined' || !scroller) return;
    const observer = new ResizeObserver(measure);
    observer.observe(scroller);
    return () => observer.disconnect();
  });
  $: [start, end] = visibleRange(scrollTop, viewport, items.length);
  $: shown = items.slice(start, end).map((item, i) => ({ item, index: start + i }));

  const keyOf = (item: HistoryItem) => (item.kind === 'unsaved' ? 'unsaved' : item.row.hash);

  // The menu opens where the pointer is, or under the pill a key pressed.
  let menu: HistoryActions;
  function openMenu(e: MouseEvent, node: HistoryNode) {
    const at = e.currentTarget instanceof HTMLElement ? e.currentTarget : null;
    const box = at?.getBoundingClientRect();
    const keyed = e.detail === 0 && e.type === 'click' && box;
    void menu.open(node, keyed ? box.left : e.clientX, keyed ? box.bottom + 4 : e.clientY, at);
  }

  // You are here arrives at its new commit after a switch or a pull: a
  // 360 ms halo, a short fade with reduced motion.
  let seen = { clone: '', head: '' };
  let arrived = '';
  $: if ($history.phase === 'ready') {
    const clone = `${$history.source}\n${$history.repo}`;
    if (clone === seen.clone && $history.headHash !== seen.head) arrived = $history.headHash;
    seen = { clone, head: $history.headHash };
  }
  const when = (seconds: number) => dates.format(new Date(seconds * 1000));
</script>

<svelte:window on:resize={measure} />

<div class="history" class:reduced={$reducedMotion}>
  <div class="history-bar">
    <label class="terms-toggle" title={$t('history.gitTermsHelp')}>
      <input type="checkbox" role="switch" checked={$gitTerms} on:change={(e) => setGitTerms(e.currentTarget.checked)} />
      {$t('history.gitTerms')}
    </label>
  </div>
  <div class="history-body">
    <div class="history-list" role="list" aria-label={$t('history.title')} aria-busy={$history.phase === 'loading' || $history.more === 'loading'}
      bind:this={scroller} on:scroll={measure}>
      {#if $history.phase === 'loading' || $history.phase === 'idle'}
        <p class="history-note late-in">{$t('history.loading')}</p>
      {:else if $history.phase === 'failed' && $history.problem}
        <ErrorExplanation info={$history.problem} {accountKey} {actions} />
        <button type="button" class="history-button" on:click={() => history.retry()}>{$t('history.retry')}</button>
      {:else if items.length === 0}
        <p class="history-note">{$t('history.empty')}</p>
      {:else}
        <div class="history-space" style="height:{items.length * ROW_HEIGHT}px">
          {#each shown as { item, index } (keyOf(item))}
            <div class="history-row" class:unsaved-row={item.kind === 'unsaved'} role="listitem" aria-posinset={index + 1} aria-setsize={items.length}
              style="transform:translateY({index * ROW_HEIGHT}px)"
              use:contextMenu={(e) => item.kind === 'commit' && openMenu(e, { kind: 'commit', hash: item.row.hash, branch: '' })}>
              <svg class="gutter" width={gw} height={ROW_HEIGHT} viewBox="0 0 {gw} {ROW_HEIGHT}" aria-hidden="true">
                {#if item.kind === 'unsaved'}
                  {#each item.lanes as lane}
                    <path class="edge" d={edgePath({ from: lane, to: lane, kind: 'pass' })} />
                  {/each}
                  <path class="edge dashed" style="stroke:{sc('dirty')}" d={edgePath({ from: item.lane, to: item.lane, kind: 'out' })} />
                  <circle class="node unsaved" style="stroke:{sc('dirty')}" cx={laneX(item.lane)} cy={ROW_HEIGHT / 2} r="5" />
                {:else}
                  {@const row = item.row}
                  {#each row.edges ?? [] as e}
                    <path class="edge" class:main={e.main} class:dashed={e.incoming} d={edgePath(e)} />
                  {/each}
                  {#if item.unsavedAbove && !(row.edges ?? []).some((e) => e.kind === 'in')}
                    <path class="edge dashed" style="stroke:{sc('dirty')}" d={edgePath({ from: row.lane, to: row.lane, kind: 'in' })} />
                  {/if}
                  {#if item.here}
                    <circle class="halo" class:arrive={row.hash === arrived} cx={laneX(row.lane)} cy={ROW_HEIGHT / 2} r="10" />
                    {#if row.unpublished}<circle class="node ring" style="stroke:{sc('ahead')}" cx={laneX(row.lane)} cy={ROW_HEIGHT / 2} r="8" />{/if}
                  {/if}
                  <circle class="node" class:here={item.here} class:joined={item.here && row.hash === joined} class:main={row.main} class:ring={row.unpublished && !item.here} class:ghost={row.incoming}
                    style={row.unpublished && !item.here ? `stroke:${sc('ahead')}` : row.incoming ? `stroke:${sc('behind')}` : ''}
                    cx={laneX(row.lane)} cy={ROW_HEIGHT / 2} r={item.here ? 6 : 5} />
                {/if}
              </svg>
              <div class="history-text">
                {#if item.kind === 'unsaved'}
                  <div class="history-line">
                    <span class="tag" style="color:{sc('dirty')}">{$t('history.unsaved')}{#if $gitTerms}<span class="term" translate="no">{GIT_TERM.unsaved}</span>{/if}</span>
                  </div>
                  <div class="history-meta">{$t('history.unsavedFiles', { n: dirtyCount })}</div>
                {:else}
                  {@const row = item.row}
                  <div class="history-line">
                    {#if item.here}
                      <span class="tag here">{$t('history.here')}{#if $gitTerms}<span class="term" translate="no">{GIT_TERM.here}</span>{/if}</span>
                    {/if}
                    {#each labels.get(row.hash) ?? [] as label}
                      {@const node = { kind: label.remote ? 'remoteBranch' : 'localBranch', hash: row.hash, branch: label.name } as const}
                      <button type="button" class="pill" class:remote={label.remote} class:current={label.current} translate="no" title={label.name} aria-haspopup="menu"
                        on:click={(e) => openMenu(e, node)} on:contextmenu|preventDefault|stopPropagation={(e) => openMenu(e, node)}>
                        {#if label.upstream}<svg class="cloud" viewBox="0 0 24 24" aria-label={$t('history.cloud')} role="img"><path d="M7 18h10a4 4 0 0 0 .5-7.97A6 6 0 0 0 6.2 9.1 4.5 4.5 0 0 0 7 18z" /></svg>{/if}<span class="pill-name">{label.name}</span>
                      </button>
                    {/each}
                    {#if row.unpublished}
                      <span class="tag" style="color:{sc('ahead')}">{$t('history.unpublished')}{#if $gitTerms}<span class="term" translate="no">{GIT_TERM.unpublished}</span>{/if}</span>
                    {/if}
                    {#if row.incoming}
                      <span class="tag" style="color:{sc('behind')}">{$t('history.incoming')}{#if $gitTerms}<span class="term" translate="no">{GIT_TERM.incoming}</span>{/if}</span>
                    {/if}
                    <span class="subject" translate="no">{row.subject}</span>
                  </div>
                  <div class="history-meta">
                    <span translate="no">{row.author}</span><span aria-hidden="true">·</span><time datetime={new Date(row.time * 1000).toISOString()}>{when(row.time)}</time>
                    {#if $gitTerms}<span class="hash term" translate="no">{shortHash(row.hash)}</span>{/if}
                  </div>
                {/if}
              </div>
            </div>
          {/each}
        </div>
        {#if $history.next}
          <div class="history-foot">
            {#if $history.more === 'failed' && $history.moreProblem}
              <ErrorExplanation info={$history.moreProblem} {accountKey} {actions} />
            {/if}
            <button type="button" class="history-button" disabled={$history.more === 'loading'} on:click={() => history.more()}>
              {$history.more === 'loading' ? $t('history.moreLoading') : $t('history.more')}
            </button>
          </div>
        {:else}
          <p class="history-note history-end">{$t('history.start')}</p>
        {/if}
      {/if}
    </div>
    <aside class="history-panel" aria-live="polite">
      {#key step}
        <div class="panel-card" style="--step:{sc(STEP_COLOR[step])}">
          <h3 class="panel-title"><span class="panel-dot" aria-hidden="true"></span>{$t(STEP_TEXT[step].title)}{#if $gitTerms && STEP_TERM[step]}<span class="term" translate="no">{STEP_TERM[step]}</span>{/if}</h3>
          <p class="panel-body">{$t(STEP_TEXT[step].body, { n: stepCount })}</p>
          {#if step === 'unsaved'}
            <SavePanel {source} {repo} {state} {accountKey} {actions} onSaved={(hash) => (joined = hash)} />
          {:else if mode !== 'none'}
            <PublishPanel {source} {repo} {state} {mode} branch={$history.head} {onPull} {accountKey} {actions} />
          {/if}
        </div>
      {/key}
    </aside>
  </div>
  <HistoryActions bind:this={menu} {source} {repo} />
</div>

<style>
  .history { position: relative; flex: 1; min-height: 0; display: flex; flex-direction: column; gap: 8px; }
  .history-bar { display: flex; justify-content: flex-end; }
  .terms-toggle { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; color: var(--text-secondary); cursor: pointer; }
  .history-body { flex: 1; min-height: 0; display: flex; gap: 12px; }
  .history-list { position: relative; flex: 1; min-width: 0; min-height: 0; overflow-x: hidden; overflow-y: auto; }
  .history-space { position: relative; }
  .history-row {
    position: absolute; top: 0; left: 0; right: 0; height: 44px; display: flex; align-items: center; gap: 6px;
    border-radius: 8px; padding-right: 8px;
  }
  .history-row:hover { background: var(--bg-hover); }
  .gutter { flex: none; overflow: hidden; }
  .edge { fill: none; stroke: var(--lane); stroke-width: 1.8; stroke-linecap: round; }
  .edge.main { stroke: var(--lane-main); }
  .edge.dashed { stroke-dasharray: 3 3; }
  .node { fill: var(--lane); stroke: var(--bg-card); stroke-width: 2; transition: fill 160ms ease, stroke 160ms ease; }
  .node.main { fill: var(--lane-main); }
  .node.here { fill: var(--here); stroke: none; }
  .halo { fill: rgba(var(--here-rgb), 0.22); transform-box: fill-box; transform-origin: center; }
  .halo.arrive { animation: here-in 360ms ease-out; }
  .node.ring { fill: var(--bg-card); stroke-width: 2; }
  .node.ghost { fill: var(--bg-card); stroke-width: 1.6; stroke-dasharray: 2 2; }
  .node.unsaved { fill: var(--bg-card); stroke-width: 1.8; stroke-dasharray: 2.5 2; }
  .history-text { min-width: 0; flex: 1; display: flex; flex-direction: column; gap: 2px; }
  .history-line { display: flex; align-items: center; gap: 6px; min-width: 0; overflow: hidden; }
  .subject { font-size: 13.5px; font-weight: 500; color: var(--text-primary); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
  .history-meta {
    display: flex; gap: 6px; font-size: 12px; color: var(--text-muted); font-variant-numeric: tabular-nums;
    white-space: nowrap; overflow: hidden;
  }
  .pill {
    flex: 0 1 auto; min-width: 0; max-width: 45%; display: inline-flex; align-items: center; gap: 3px; border: 1px solid var(--border-hover); border-radius: 999px;
    padding: 0 7px; font-family: 'SF Mono', 'Cascadia Code', 'Consolas', monospace; font-size: 11px; line-height: 17px;
    color: var(--text-primary); background: var(--bg-card); margin: 0; cursor: pointer;
  }
  .pill-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .pill:hover { background: var(--bg-hover); }
  .pill.remote { border-style: dashed; color: var(--text-secondary); }
  .pill.current { border-color: var(--here); color: var(--here); }
  .cloud { width: 13px; height: 13px; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linejoin: round; }
  .tag { flex: none; font-size: 11px; font-weight: 600; display: inline-flex; gap: 4px; align-items: baseline; }
  .tag.here { color: var(--here); }
  .term { font-family: 'SF Mono', 'Cascadia Code', 'Consolas', monospace; font-size: 11px; font-weight: 400; color: var(--text-dim); margin-left: 4px; }
  .hash { margin-left: 0; }
  .history-note { color: var(--text-muted); font-style: italic; margin: 8px 0; }
  .history-end { font-size: 12px; padding-left: 8px; }
  .history-foot { display: flex; flex-direction: column; align-items: flex-start; gap: 6px; padding: 10px 0 4px; }
  .history-button {
    background: var(--bg-card); color: var(--text-primary); border: 1px solid var(--border-hover); border-radius: 10px;
    padding: 5px 12px; font: inherit; font-size: 12px; cursor: pointer;
  }
  .history-button:hover:not(:disabled) { background: var(--bg-hover); }
  .history-button:disabled { color: var(--text-muted); cursor: default; }
  .history-panel { flex: none; width: 280px; overflow-y: auto; }
  .panel-card {
    border: 1px solid var(--border); border-radius: 12px; padding: 12px 14px; background: var(--bg-card);
    animation: panel-in 240ms ease-out;
  }
  .panel-title { display: flex; flex-wrap: wrap; align-items: center; gap: 0 8px; margin: 0 0 6px; font-size: 15px; font-weight: 650; color: var(--text-primary); }
  /* The Git term sits under the title, in line with its words. */
  .panel-title .term { flex-basis: 100%; margin-left: 16px; }
  .panel-dot { width: 8px; height: 8px; border-radius: 50%; background: var(--step); flex: none; }
  .panel-body { margin: 0; font-size: 12px; line-height: 1.5; color: var(--text-secondary); }
  @keyframes panel-in { from { opacity: 0; transform: translateY(4px); } to { opacity: 1; transform: none; } }
  @keyframes fade-in { from { opacity: 0; } to { opacity: 1; } }
  /* Reduced motion: every transition is a 120 ms fade. */
  .reduced .panel-card { animation: fade-in 120ms linear; }
  .reduced .node { transition: opacity 120ms linear; }
  .reduced .halo.arrive { animation: fade-in 120ms linear; }
  @keyframes here-in { from { opacity: 0; transform: scale(0.4); } to { opacity: 1; transform: none; } }
  /* A version just saved: the dashed node turns solid and joins the line. */
  .node.joined { transform-box: fill-box; transform-origin: center; animation: join 280ms ease-out; }
  @keyframes join { from { opacity: 0.4; transform: scale(0.7); } to { opacity: 1; transform: none; } }
  .reduced .node.joined { animation: fade-in 120ms linear; }
  @container content (max-width: 720px) {
    .history-body { flex-direction: column; }
    .history-list { min-height: 160px; }
    .history-panel { width: auto; max-height: 40%; overflow-y: auto; }
  }
</style>
