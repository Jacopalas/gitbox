<script lang="ts">
  // The page of one clone (#547), in place of the list or beside it: Back,
  // the clone's own row as the header, so its name, status and every
  // action the list offers stay at hand, and the tabs Changes, History and
  // Git configuration. App closes it on Back and Esc.
  import { sources, repoStates } from '../stores';
  import { t } from '../i18n';
  import RepoRow from './RepoRow.svelte';
  import type { RowProps } from './RepoRow.svelte';
  import RepoDetail from './RepoDetail.svelte';

  export let repoKey: string;
  export let rowProps: RowProps;
  export let onBack: () => void;

  // repoKey is "source/repo"; a repo name holds slashes of its own.
  $: rowSourceKey = repoKey.slice(0, repoKey.indexOf('/'));
  $: repoName = repoKey.slice(repoKey.indexOf('/') + 1);
  $: state = $repoStates[repoKey] || { status: 'unknown' as const, progress: 0, behind: 0, modified: 0, untracked: 0, ahead: 0 };
  $: accountKey = $sources[rowSourceKey]?.account;
  $: ({ expandedRepo: _open, repoDetail, detailLoading, history, inlineDetail: _inline, expandClone: _expand, findWorkspaceFolder: _find, repoActions, credentialStatuses, fixProofCredential, ...shared } = rowProps);
  $: accountStatus = credentialStatuses[accountKey]?.status;
</script>

<section class="clone-page" aria-label={$t('clone.page', { name: repoName })}>
  <header class="clone-head">
    <button type="button" class="clone-back" on:click={onBack}><span aria-hidden="true">←</span> {$t('clone.back')}</button>
    <div class="clone-row">
      <RepoRow {...shared} header sourceKey={rowSourceKey} {rowSourceKey} {repoName} depth={0} childCount={0} descendants={[]}
        rowAccountKey={accountKey || rowSourceKey} {repoKey} isContainer={!!$sources[rowSourceKey]?.repos[repoName]?.container}
        {state} rowOpensDetail={false} showAccount />
    </div>
  </header>
  <RepoDetail page {state} {repoDetail} {detailLoading} {history} {accountKey} actions={repoActions(rowSourceKey, repoName, state, true, accountStatus)}
    issueActions={repoActions(rowSourceKey, repoName, state, false, accountStatus)}
    source={rowSourceKey} repo={repoName} credentialStatus={credentialStatuses[accountKey ?? '']}
    onFixCredential={() => fixProofCredential(accountKey || rowSourceKey)} onPull={() => rowProps.syncRepo(rowSourceKey, repoName)} />
</section>

<style>
  .clone-page { flex: 1; min-width: 0; min-height: 0; display: flex; flex-direction: column; gap: 8px; padding: 0 24px 12px; background: var(--bg-base); container: content / inline-size; }
  .clone-head { display: flex; flex-direction: column; align-items: flex-start; gap: 4px; }
  .clone-back {
    background: transparent; border: 1px solid transparent; border-radius: 6px; padding: 3px 8px;
    color: var(--text-secondary); font: inherit; font-size: 12px; cursor: pointer;
  }
  .clone-back:hover { background: var(--bg-hover); color: var(--text-primary); }
  .clone-row { align-self: stretch; }
</style>
