<script context="module" lang="ts">
  // contextMenu calls open on a right-click of the node it is on, instead
  // of the system menu.
  export function contextMenu(node: HTMLElement, open: (e: MouseEvent) => void) {
    let current = open;
    const listener = (e: MouseEvent) => { e.preventDefault(); current(e); };
    node.addEventListener('contextmenu', listener);
    return {
      update(next: (e: MouseEvent) => void) { current = next; },
      destroy() { node.removeEventListener('contextmenu', listener); },
    };
  }
</script>

<script lang="ts">
  // The menu of the History tab's nodes and the toast its actions end in
  // (#549). It lists the registry's actions for the node (lib/
  // history-actions.ts) and knows none of them by name. Each entry starts
  // as "Checking…" while its preflight runs on the host, then opens or
  // shows a lock and one sentence with the reason. A mutating entry whose
  // calls the session refuses is locked at once with the read-only reason.
  // Blocked entries never shake and never turn red.
  import { get } from 'svelte/store';
  import { onDestroy, tick } from 'svelte';
  import { t } from '../i18n';
  import { capabilities } from '../stores';
  import { anyBlocked } from '../readonly';
  import { activeSession } from '../session/active';
  import { bridgeFor } from '../bridge';
  import { errorText } from '../notices';
  import { gitTerms } from '../git-terms';
  import { shortHash } from '../history';
  import { actionsFor } from '../history-actions';
  import type { ActionContext, ActionToast, HistoryAction, HistoryNode, Text } from '../history-actions';

  export let source: string;
  export let repo: string;

  type Entry = { action: HistoryAction; phase: 'checking' | 'ready' | 'locked'; reason?: Text };
  type Menu = { node: HistoryNode; x: number; y: number; ctx: ActionContext; entries: Entry[]; opener: HTMLElement | null };

  let menu: Menu | null = null;
  let menuEl: HTMLElement | undefined;
  let toast: ActionToast | null = null;
  let toastTimer: ReturnType<typeof setTimeout> | undefined;

  const TOAST_MS = 8000;
  onDestroy(() => clearTimeout(toastTimer));

  function showToast(next: ActionToast) {
    clearTimeout(toastTimer);
    toast = next;
    toastTimer = setTimeout(() => { toast = null; }, TOAST_MS);
  }

  // open shows the menu of a node at a point of the window. The session's
  // bridge is captured here, so an action that ends after the window shows
  // another session still runs on its own.
  export async function open(node: HistoryNode, x: number, y: number, opener: HTMLElement | null = null) {
    const session = get(activeSession);
    const ctx: ActionContext = { source, repo, calls: bridgeFor(session), toast: showToast };
    const caps = get(capabilities);
    const entries: Entry[] = actionsFor(node.kind).map((action) => action.mutating && anyBlocked(action.calls, caps)
      ? { action, phase: 'locked', reason: { key: 'history.menu.readOnlyHost' } }
      : { action, phase: 'checking' });
    const current: Menu = { node, x, y, ctx, entries, opener };
    menu = current;
    for (const entry of entries) {
      if (entry.phase !== 'checking') continue;
      entry.action.preflight(node, ctx).then(
        (answer) => settle(current, entry, answer.available ? { phase: 'ready' } : { phase: 'locked', reason: answer.reason }),
        (e) => settle(current, entry, { phase: 'locked', reason: { key: 'history.menu.unavailable' } }, e),
      );
    }
    await tick();
    menuEl?.querySelector<HTMLElement>('[role="menuitem"]')?.focus();
  }

  function settle(owner: Menu, entry: Entry, next: Pick<Entry, 'phase' | 'reason'>, e?: unknown) {
    if (e) console.error(e);
    if (menu !== owner) return;
    Object.assign(entry, next);
    menu = menu;
  }

  function close() {
    const opener = menu?.opener;
    menu = null;
    opener?.focus();
  }

  async function choose(entry: Entry) {
    if (!menu || entry.phase !== 'ready') return;
    const { node, ctx } = menu;
    close();
    await attempt(() => entry.action.run(node, ctx), entry.action.label(node));
  }

  async function follow() {
    const next = toast?.follow;
    clearTimeout(toastTimer);
    toast = null;
    if (next) await attempt(next.run, next.label);
  }

  // attempt runs an action; a failure becomes a notice of the session
  // the action started in, named after the action.
  async function attempt(run: () => Promise<void>, name: Text) {
    const session = get(activeSession);
    try {
      await run();
    } catch (e) {
      const tr = get(t);
      session.pushNotice('error', tr('history.menu.failed', { action: tr(name.key, name.values) }), [errorText(e)]);
    }
  }

  // Arrows move between the entries, Esc closes the menu and keeps the
  // clone page open.
  function keys(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      close();
      return;
    }
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    e.preventDefault();
    const items = [...(menuEl?.querySelectorAll<HTMLElement>('[role="menuitem"]') ?? [])];
    const at = items.indexOf(document.activeElement as HTMLElement);
    items[(at + (e.key === 'ArrowDown' ? 1 : items.length - 1)) % items.length]?.focus();
  }

  function outside(e: MouseEvent) {
    if (menu && !(e.target instanceof Node && menuEl?.contains(e.target))) menu = null;
  }

  const say = (text: Text) => $t(text.key, text.values);
  $: name = menu ? menu.node.branch || shortHash(menu.node.hash) : '';
</script>

<svelte:window on:mousedown={outside} on:blur={() => (menu = null)} />

{#if menu}
  <div class="history-menu" role="menu" tabindex="-1" aria-label={$t('history.menu.label', { name })}
    style="left:{menu.x}px; top:{menu.y}px" bind:this={menuEl} on:keydown={keys}>
    <div class="menu-head" translate="no">{name}</div>
    {#each menu.entries as entry (entry.action.id)}
      <button type="button" role="menuitem" class="menu-item" class:locked={entry.phase === 'locked'}
        aria-disabled={entry.phase !== 'ready'} on:click={() => choose(entry)}>
        <span class="menu-label">
          {#if entry.phase === 'locked'}
            <svg class="lock" viewBox="0 0 24 24" aria-hidden="true"><rect x="5" y="11" width="14" height="10" rx="2" /><path d="M8 11V8a4 4 0 0 1 8 0v3" /></svg>
          {/if}
          {say(entry.action.label(menu.node))}{#if $gitTerms && entry.action.term}<span class="term" translate="no">{entry.action.term}</span>{/if}
        </span>
        {#if entry.phase === 'checking'}
          <span class="menu-reason">{$t('history.menu.checking')}</span>
        {:else if entry.phase === 'locked' && entry.reason}
          <span class="menu-reason">{say(entry.reason)}</span>
        {/if}
      </button>
    {:else}
      <p class="menu-empty">{$t('history.menu.empty')}</p>
    {/each}
  </div>
{/if}

{#if toast}
  <div class="history-toast" role="status">
    <span>{say(toast.text)}</span>
    {#if toast.follow}
      <button type="button" class="toast-button" on:click={follow}>{say(toast.follow.label)}</button>
    {/if}
    <button type="button" class="toast-close" aria-label={$t('history.toast.close')} on:click={() => { clearTimeout(toastTimer); toast = null; }}><svg class="close" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" /></svg></button>
  </div>
{/if}

<style>
  .history-menu {
    position: fixed; z-index: 40; min-width: 220px; max-width: 340px; padding: 6px;
    background: var(--bg-card); border: 1px solid var(--border); border-radius: 12px;
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.18); display: flex; flex-direction: column; gap: 2px;
  }
  .menu-head {
    font-family: 'SF Mono', 'Cascadia Code', 'Consolas', monospace; font-size: 11px; color: var(--text-muted);
    padding: 4px 8px 6px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
  }
  .menu-item {
    display: flex; flex-direction: column; align-items: flex-start; gap: 2px; text-align: left;
    background: none; border: none; border-radius: 8px; padding: 6px 8px; font: inherit; font-size: 13px;
    color: var(--text-primary); cursor: pointer;
  }
  .menu-item:hover:not(.locked), .menu-item:focus-visible { background: var(--bg-hover); outline: none; }
  .menu-item.locked { color: var(--text-muted); cursor: default; }
  .menu-label { display: inline-flex; align-items: baseline; gap: 6px; }
  .lock { width: 13px; height: 13px; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linecap: round; align-self: center; flex: none; }
  .menu-reason { font-size: 12px; color: var(--text-secondary); line-height: 1.4; }
  .menu-empty { margin: 0; padding: 6px 8px; font-size: 12px; color: var(--text-muted); }
  .term { font-family: 'SF Mono', 'Cascadia Code', 'Consolas', monospace; font-size: 11px; color: var(--text-dim); }
  /* The toast sits at the foot of the History tab, inside the clone page:
     fixed to the window, the bars under the page covered it. */
  .history-toast {
    position: absolute; z-index: 40; left: 50%; bottom: 12px; transform: translateX(-50%);
    display: flex; align-items: center; gap: 10px; width: max-content; max-width: calc(100% - 24px); box-sizing: border-box;
    background: var(--bg-card); border: 1px solid var(--border); border-radius: 12px; padding: 8px 10px 8px 14px;
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.18); font-size: 13px; color: var(--text-primary);
  }
  .toast-button {
    background: var(--bg-card); color: var(--text-primary); border: 1px solid var(--border-hover); border-radius: 10px;
    padding: 4px 10px; font: inherit; font-size: 12px; cursor: pointer; flex: none;
  }
  .toast-button:hover { background: var(--bg-hover); }
  .toast-close { background: none; border: none; color: var(--text-muted); cursor: pointer; padding: 2px; flex: none; display: inline-flex; }
  .close { width: 14px; height: 14px; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linecap: round; }
</style>
