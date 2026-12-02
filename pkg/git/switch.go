package git

import (
	"context"
	"strings"
)

// SwitchBlock is why a clone cannot switch to a branch (#549). The empty
// value means it can.
type SwitchBlock string

const (
	// SwitchGone: the branch is not in the clone any more.
	SwitchGone SwitchBlock = "gone"
	// SwitchCurrent: the clone is already on the branch.
	SwitchCurrent SwitchBlock = "current"
	// SwitchLocalExists: a remote branch whose local branch already exists;
	// the switch to the local one is that branch's own.
	SwitchLocalExists SwitchBlock = "localExists"
	// SwitchWorktree: another worktree of the clone has the branch out.
	SwitchWorktree   SwitchBlock = "worktree"
	SwitchConflict   SwitchBlock = "conflict"
	SwitchInProgress SwitchBlock = "inProgress"
	SwitchDirty      SwitchBlock = "dirty"
)

// SwitchCheck is the answer of the switch preflight.
type SwitchCheck struct {
	Block SwitchBlock `json:"block,omitempty"`
	// Branch is the local branch the switch lands on: the branch itself, or
	// the one a remote branch becomes.
	Branch string `json:"branch"`
	// Worktree is the folder that has Branch out, for SwitchWorktree.
	Worktree string `json:"worktree,omitempty"`
	// Changes counts the changed and new files, for SwitchDirty.
	Changes int `json:"changes,omitempty"`
}

// SwitchResult is what a switch did. When Check.Block is set the switch
// was refused and the clone is as it was.
type SwitchResult struct {
	Check SwitchCheck `json:"check"`
	// Previous is the branch the clone was on; empty when HEAD was
	// detached.
	Previous string `json:"previous,omitempty"`
	// Files counts the files in the folder the switch changed; -1 when
	// they could not be counted.
	Files int `json:"files"`
}

// PreviewSwitch says whether the clone at repoPath can switch to branch: a
// local branch, or a remote branch such as "origin/main" when remote is set.
// It only reads the clone.
func PreviewSwitch(ctx context.Context, repoPath, branch string, remote bool) (SwitchCheck, error) {
	check, _, err := switchPreflight(ctx, repoPath, branch, remote)
	return check, err
}

// SwitchBranch switches the clone at repoPath to branch with git switch.
// A remote branch becomes a local branch that tracks it. The preflight runs
// again here, right before git, so a clone that changed since the menu
// opened is refused with the reason it has now.
func SwitchBranch(ctx context.Context, repoPath, branch string, remote bool) (SwitchResult, error) {
	check, st, err := switchPreflight(ctx, repoPath, branch, remote)
	if err != nil || check.Block != "" {
		return SwitchResult{Check: check}, err
	}
	before, err := headCommit(ctx, repoPath)
	if err != nil {
		return SwitchResult{Check: check}, err
	}
	args := []string{"switch", "--no-guess", check.Branch}
	if remote {
		args = []string{"switch", "--create", check.Branch, "--track", "refs/remotes/" + branch}
	}
	if err := runContext(ctx, repoPath, args...); err != nil {
		return SwitchResult{Check: check}, err
	}
	result := SwitchResult{Check: check, Files: -1}
	if st.Branch != detachedHead {
		result.Previous = st.Branch
	}
	if after, err := headCommit(ctx, repoPath); err == nil {
		result.Files = changedFiles(ctx, repoPath, before, after)
	}
	return result, nil
}

// detachedHead is the branch git status names for a detached HEAD.
const detachedHead = "(detached)"

// switchPreflight checks the target first, since its reasons hold whatever
// happens to the working tree, and then the working tree, with the pull's
// own rules: conflicts, an operation in progress, then changed or new
// files. It returns the status it read.
func switchPreflight(ctx context.Context, repoPath, branch string, remote bool) (SwitchCheck, RepoStatus, error) {
	local := branch
	if remote {
		var err error
		if local, err = remoteBranchLocalName(ctx, repoPath, branch); err != nil {
			return SwitchCheck{}, RepoStatus{}, err
		}
	}
	check := SwitchCheck{Branch: local}
	// A name git would read as an option, or no name, is no branch.
	if local == "" || strings.HasPrefix(local, "-") || strings.HasPrefix(branch, "-") {
		check.Block = SwitchGone
		return check, RepoStatus{}, nil
	}
	refs, err := existingRefs(ctx, repoPath, "refs/heads/"+local, "refs/remotes/"+branch)
	if err != nil {
		return SwitchCheck{}, RepoStatus{}, err
	}
	reason, st, err := PullPreflightContext(ctx, repoPath)
	if err != nil {
		return SwitchCheck{}, RepoStatus{}, err
	}
	switch {
	case remote && !refs["refs/remotes/"+branch], !remote && !refs["refs/heads/"+local]:
		check.Block = SwitchGone
	case st.Branch == local:
		check.Block = SwitchCurrent
	case remote && refs["refs/heads/"+local]:
		check.Block = SwitchLocalExists
	}
	if check.Block != "" {
		return check, st, nil
	}
	worktrees, err := LinkedWorktrees(ctx, repoPath)
	if err != nil {
		return SwitchCheck{}, RepoStatus{}, err
	}
	for _, w := range worktrees {
		if !w.Detached && w.Branch == local {
			check.Block, check.Worktree = SwitchWorktree, w.Path
			return check, st, nil
		}
	}
	switch reason {
	case PullConflict:
		check.Block = SwitchConflict
	case PullInProgress:
		check.Block = SwitchInProgress
	case PullDirty:
		check.Block, check.Changes = SwitchDirty, st.Changed+st.Untracked
	}
	return check, st, nil
}

// remoteBranchLocalName is the local branch a remote branch becomes: its
// name without the remote's, such as "feature/x" for "origin/feature/x".
// The longest remote name that prefixes it wins, so a remote with a slash
// in its name works too. A branch no remote owns has no local name.
func remoteBranchLocalName(ctx context.Context, repoPath, branch string) (string, error) {
	out, err := localObjectOutput(ctx, repoPath, "remote")
	if err != nil {
		return "", err
	}
	local, best := "", -1
	for remote := range strings.SplitSeq(out, "\n") {
		remote = strings.TrimSuffix(remote, "\r")
		if rest, ok := strings.CutPrefix(branch, remote+"/"); ok && remote != "" && len(remote) > best {
			local, best = rest, len(remote)
		}
	}
	if best < 0 {
		return "", nil
	}
	return local, nil
}

// existingRefs reports which of the full ref names exist. for-each-ref
// also matches the refs under a name, so only exact names count.
func existingRefs(ctx context.Context, repoPath string, names ...string) (map[string]bool, error) {
	out, err := localObjectOutput(ctx, repoPath, append([]string{"--no-optional-locks", "for-each-ref", "--format=%(refname)", "--"}, names...)...)
	if err != nil {
		return nil, err
	}
	found := make(map[string]bool, len(names))
	for line := range strings.SplitSeq(out, "\n") {
		for _, name := range names {
			if line == name {
				found[name] = true
			}
		}
	}
	return found, nil
}

// changedFiles counts the files that differ between two commits, or -1
// when git cannot tell without fetching.
func changedFiles(ctx context.Context, repoPath, before, after string) int {
	if before == "" || after == "" {
		return -1
	}
	if before == after {
		return 0
	}
	out, err := localObjectOutput(ctx, repoPath, "--no-optional-locks", "diff", "--name-only", "--no-renames", "-z", before, after, "--")
	if err != nil {
		return -1
	}
	return strings.Count(out, "\x00")
}
