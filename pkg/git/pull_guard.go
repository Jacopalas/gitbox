package git

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// PullSkipReason describes a working-tree condition that prevents a pull.
type PullSkipReason string

const (
	PullDirty      PullSkipReason = "dirty"
	PullConflict   PullSkipReason = "conflict"
	PullInProgress PullSkipReason = "inProgress"
)

// PullPreflightContext checks local work immediately before a pull. It reports
// the status it observed so the caller can explain a skip without rescanning.
func PullPreflightContext(ctx context.Context, repoPath string) (PullSkipReason, RepoStatus, error) {
	summary, err := PullStatusContext(ctx, repoPath)
	if err != nil {
		return "", RepoStatus{}, err
	}
	if summary.Branch == "" {
		return "", RepoStatus{}, newGitErrorContext(ctx, "status", errMalformedStatus, nil)
	}
	if PullWorkReason(summary, false) == PullConflict {
		return PullConflict, summary, nil
	}

	inProgress, err := operationInProgress(ctx, repoPath)
	if err != nil {
		return "", RepoStatus{}, err
	}
	return PullWorkReason(summary, inProgress), summary, nil
}

// operationInProgress reports whether a merge, rebase, cherry-pick or bisect
// has stopped in the clone. Linked worktrees keep that state in their
// private Git directory, so it asks Git where the directory is.
func operationInProgress(ctx context.Context, repoPath string) (bool, error) {
	out, err := outputContext(ctx, repoPath, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return false, err
	}
	dir, ok := strings.CutSuffix(out, "\n")
	if !ok || !filepath.IsAbs(dir) {
		return false, newGitErrorContext(ctx, "rev-parse", errors.New("invalid Git directory"), nil)
	}
	inProgress, err := pullInProgress(ctx, dir)
	if err != nil {
		return false, newGitErrorContext(ctx, "status", err, nil)
	}
	return inProgress, nil
}

// PullStatusContext reads the working tree flags required for pull eligibility.
func PullStatusContext(ctx context.Context, repoPath string) (RepoStatus, error) {
	st, err := readStatus(ctx, repoPath, "--untracked-files=normal", "--ignore-submodules=none", "--ahead-behind")
	if err != nil {
		return RepoStatus{}, err
	}
	return st.summary(), nil
}

// PullWorkReason classifies working-tree evidence shared by status and pull.
func PullWorkReason(st RepoStatus, inProgress bool) PullSkipReason {
	switch {
	case st.Conflicts > 0:
		return PullConflict
	case inProgress:
		return PullInProgress
	case st.Changed > 0 || st.Untracked > 0:
		return PullDirty
	default:
		return ""
	}
}

// StatusPullWorkReason augments a status read with operation markers, without
// starting another Git process.
func StatusPullWorkReason(ctx context.Context, repoPath string, st RepoStatus) (PullSkipReason, error) {
	dir, err := gitDir(repoPath)
	if err != nil {
		return "", err
	}
	inProgress, err := pullInProgress(ctx, dir)
	if err != nil {
		return "", err
	}
	return PullWorkReason(st, inProgress), nil
}

func pullInProgress(ctx context.Context, dir string) (bool, error) {
	for _, marker := range [...]string{"MERGE_HEAD", "REBASE_HEAD", "rebase-apply", "rebase-merge", "CHERRY_PICK_HEAD", "sequencer", "BISECT_LOG"} {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		_, err := os.Lstat(filepath.Join(dir, marker))
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}
