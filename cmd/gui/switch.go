package main

import (
	"context"

	"github.com/LuisPalacios/gitbox/pkg/config"
	"github.com/LuisPalacios/gitbox/pkg/git"
	"github.com/LuisPalacios/gitbox/pkg/status"
)

// Switching branches from the History tab (#549). Both halves run on the
// host that holds the clone, through Backend, and a server serves them. A
// read-only host refuses the switch, and its window locks it: the host's
// greeting says it is read-only, and the session's GitWrites capability
// follows (readonly.ts).

// PreviewSwitch says whether the clone can switch to branch, a remote
// branch when remote is set, or why not. It only reads the clone.
func (a *sessionAPI) PreviewSwitch(sourceKey, repoKey, branch string, remote bool) (git.SwitchCheck, error) {
	return a.be().PreviewSwitch(sourceKey, repoKey, branch, remote)
}

// SwitchBranch switches the clone to branch. It checks again under the
// clone gate, so a clone that changed since the preview is refused with its
// current reason. After a switch it asks for a status pass, whose
// status:updated gives the window the clone's new branch.
func (a *sessionAPI) SwitchBranch(sourceKey, repoKey, branch string, remote bool) (git.SwitchResult, error) {
	return a.be().SwitchBranch(sourceKey, repoKey, branch, remote)
}

// previewSwitchLocal is the local backend's PreviewSwitch.
func (s *localSession) previewSwitchLocal(sourceKey, repoKey, branch string, remote bool) (git.SwitchCheck, error) {
	cfg := s.snapshotRefreshConfig()
	repo, ok := cfg.Sources[sourceKey].Repos[repoKey]
	if !ok {
		return git.SwitchCheck{}, config.ErrNotFound
	}
	ctx, cancel := context.WithTimeout(s.refreshContext(), statusTimeout)
	defer cancel()
	return git.PreviewSwitch(ctx, status.RepoPath(cfg, sourceKey, repoKey, repo), branch, remote)
}

// switchBranchLocal is the local backend's SwitchBranch. It holds the clone
// gate that fetch and pull take, and refuses a clone whose settings Gitbox
// does not trust: git switch runs the clone's hooks.
func (s *localSession) switchBranchLocal(sourceKey, repoKey, branch string, remote bool) (git.SwitchResult, error) {
	if s.shell.isReadOnly() {
		return git.SwitchResult{}, &remoteError{remoteReadOnly, "the host is read-only: the clone stays as it is"}
	}
	cfg := s.snapshotRefreshConfig()
	repo, ok := cfg.Sources[sourceKey].Repos[repoKey]
	if !ok {
		return git.SwitchResult{}, config.ErrNotFound
	}
	path := status.RepoPath(cfg, sourceKey, repoKey, repo)
	ctx := s.refreshContext()
	report, unlock, err := s.prepareClone(ctx, cfg, repoRef{sourceKey, repoKey}, path, nil, nil)
	if err != nil {
		return git.SwitchResult{}, err
	}
	if len(report.Trust) > 0 {
		unlock()
		return git.SwitchResult{}, report.Trust[0].Err()
	}
	switchCtx, cancel := context.WithTimeout(ctx, pullTimeout)
	result, err := git.SwitchBranch(switchCtx, path, branch, remote)
	cancel()
	unlock()
	if err == nil && result.Check.Block == "" {
		s.requestStatus(true, true) // local reads only: no upstream probe
	}
	return result, err
}
