package git

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// CommitFile is one changed path that a commit can take (#550).
type CommitFile struct {
	Path string `json:"path"`
	// OrigPath is the old path of a rename staged in the index.
	OrigPath string `json:"origPath,omitempty"`
	// Kind is "modified", "added", "deleted", "renamed" or "untracked".
	Kind string `json:"kind"`
}

// CommitCheck is what a commit would start from: the branch, the files it
// can take and, when Gitbox would not start it, the code that says why.
type CommitCheck struct {
	Branch  string       `json:"branch"`
	Blocked GitCode      `json:"blocked,omitempty"`
	Files   []CommitFile `json:"files"`
}

// CommitRequest is one commit: the paths to save, out of the check's
// files, the message, and the identity it carries as author and committer.
type CommitRequest struct {
	Paths       []string
	Message     string
	Name, Email string
}

// commitHooks are the hooks that can stop a commit.
var commitHooks = [...]string{"pre-commit", "prepare-commit-msg", "commit-msg"}

// rollbackTimeout bounds the unstaging of new files after a failed commit,
// which runs even when the commit's context ended.
const rollbackTimeout = 10 * time.Second

// CommitPreflightContext reads the clone for a commit without changing it.
// Blocked is empty only when the clone is on a branch, with no conflict,
// no operation in progress, no file staged in part, no signing that could
// ask for input, and something to save.
func CommitPreflightContext(ctx context.Context, repoPath string) (CommitCheck, error) {
	snap, err := readStatus(ctx, repoPath, "--untracked-files=normal", "--ignore-submodules=none")
	if err != nil {
		return CommitCheck{}, err
	}
	st := snap.summary()
	if st.Branch == "" {
		return CommitCheck{}, newGitErrorContext(ctx, "status", errMalformedStatus, nil)
	}
	check := CommitCheck{Branch: st.Branch, Files: commitFiles(snap.records)}
	inProgress, err := operationInProgress(ctx, repoPath)
	if err != nil {
		return CommitCheck{}, err
	}
	signing, err := signingConfigured(ctx, repoPath)
	if err != nil {
		return CommitCheck{}, err
	}
	switch {
	case st.Branch == "(detached)":
		check.Blocked = CodeDetached
	case st.Conflicts > 0:
		check.Blocked = CodeConflict
	case inProgress:
		check.Blocked = CodeInProgress
	case slices.ContainsFunc(snap.records, stagedInPart):
		check.Blocked = CodePartiallyStaged
	case signing:
		check.Blocked = CodeSigningNeedsInput
	case len(check.Files) == 0:
		check.Blocked = CodeNothingToCommit
	}
	return check, nil
}

// CommitContext saves the selected paths as one commit and returns its hash.
// It checks the clone again first. New files are staged for the commit and
// unstaged again when it fails. The message reaches Git through its input,
// byte for byte, and the identity through the environment, so neither the
// clone's settings nor the user's shell choose the author. Hooks run.
func CommitContext(ctx context.Context, repoPath string, req CommitRequest) (string, error) {
	check, err := CommitPreflightContext(ctx, repoPath)
	if err != nil {
		return "", err
	}
	if check.Blocked != "" {
		return "", refused("commit", check.Blocked)
	}
	if req.Name == "" || req.Email == "" {
		return "", refused("commit", CodeUnverifiedIdentity)
	}
	if strings.TrimSpace(req.Message) == "" {
		return "", refused("commit", CodeEmptyMessage)
	}
	if len(req.Paths) == 0 {
		return "", refused("commit", CodeNothingSelected)
	}
	paths, untracked, ok := commitPaths(check.Files, req.Paths)
	if !ok {
		return "", refused("commit", CodeSelectionChanged)
	}

	if len(untracked) > 0 {
		if err := runContext(ctx, repoPath, append([]string{"--literal-pathspecs", "add", "--"}, untracked...)...); err != nil {
			return "", err
		}
	}
	args := append([]string{"--literal-pathspecs", "commit", "--quiet", "--file=-", "--only", "--"}, paths...)
	res, err := Default.Run(ctx, Request{
		Dir:   repoPath,
		Args:  args,
		Stdin: strings.NewReader(req.Message),
		extraEnv: []string{
			"GIT_AUTHOR_NAME=" + req.Name, "GIT_AUTHOR_EMAIL=" + req.Email,
			"GIT_COMMITTER_NAME=" + req.Name, "GIT_COMMITTER_EMAIL=" + req.Email,
		},
	})
	if err != nil {
		e := failure(ctx, "commit", err, res, res.combined())
		switch lower := strings.ToLower(e.stderr); {
		case ctx.Err() != nil:
		case strings.Contains(lower, "failed to sign"):
			e.reclassify(CodeSigningNeedsInput)
		case res.ExitCode == 1 && commitHooksPresent(ctx, repoPath):
			// Git exits 1 when a hook stops the commit and prints only
			// what the hook printed.
			e.reclassify(CodeHookRejected)
		}
		if len(untracked) > 0 {
			undo, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
			_ = runContext(undo, repoPath, append([]string{"--literal-pathspecs", "reset", "--quiet", "--"}, untracked...)...)
			cancel()
		}
		return "", e
	}
	head, err := outputContext(ctx, repoPath, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(head), nil
}

// commitFiles lists the paths of a status read that a commit can take.
func commitFiles(records []statusRecord) []CommitFile {
	files := []CommitFile{}
	for _, r := range records {
		file := CommitFile{Path: r.path}
		switch {
		case r.kind == '?':
			file.Kind = "untracked"
		case r.kind == '2':
			file.Kind, file.OrigPath = "renamed", r.origPath
		case r.kind != '1':
			continue // a conflict blocks the commit
		case r.xy[0] == 'D' || r.xy[1] == 'D':
			file.Kind = "deleted"
		case r.xy[0] == 'A':
			file.Kind = "added"
		default:
			file.Kind = "modified"
		}
		files = append(files, file)
	}
	return files
}

// stagedInPart reports a tracked file whose index and working tree both
// differ from what is saved: a commit of the file would drop one of them.
func stagedInPart(r statusRecord) bool {
	return (r.kind == '1' || r.kind == '2') && r.xy[0] != '.' && r.xy[1] != '.'
}

// commitPaths turns the selection into the pathspecs of the commit, with a
// rename's old path beside its new one, and the new files to stage first.
// ok is false when a selected path is not among files.
func commitPaths(files []CommitFile, selected []string) (paths, untracked []string, ok bool) {
	for _, path := range selected {
		i := slices.IndexFunc(files, func(f CommitFile) bool { return f.Path == path })
		if i < 0 || slices.Contains(paths, path) {
			return nil, nil, false
		}
		paths = append(paths, path)
		switch f := files[i]; {
		case f.Kind == "untracked":
			untracked = append(untracked, path)
		case f.OrigPath != "":
			paths = append(paths, f.OrigPath)
		}
	}
	return paths, untracked, true
}

// signingConfigured reports whether a commit here would be signed. Git's
// signers (gpg through its agent's pinentry, ssh-keygen, an agent such as a
// password manager's) can ask for a passphrase or a touch outside Git, in a
// dialog or on a terminal, where no Git setting can stop them. Gitbox
// leaves those commits to the terminal, and never turns signing off.
func signingConfigured(ctx context.Context, repoPath string) (bool, error) {
	out, err := outputContext(ctx, repoPath, "config", "--bool", "--get", "commit.gpgsign")
	if exitCode(err) == 1 {
		return false, nil // not set
	}
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) == "true", nil
}

// commitHooksPresent reports whether the clone has a hook that can stop a
// commit, in core.hooksPath or the Git directory's hooks folder.
func commitHooksPresent(ctx context.Context, repoPath string) bool {
	out, err := outputContext(ctx, repoPath, "rev-parse", "--git-path", "hooks")
	if err != nil {
		return false
	}
	dir := strings.TrimSpace(out)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(repoPath, dir)
	}
	for _, name := range commitHooks {
		info, err := os.Stat(filepath.Join(dir, name))
		if err == nil && info.Mode().IsRegular() {
			return true
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return true // a hook may be there: say so rather than guess another cause
		}
	}
	return false
}
