package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// writeClone is a clone of a bare remote with one saved version, under an
// isolated Git config. The clone's own user is not the one a commit must
// carry.
func writeClone(t *testing.T) (clone, bare string) {
	t.Helper()
	isolateGit(t)
	clone, bare = initTestRepo(t)
	runGit(t, clone, "config", "user.name", "Clone Default")
	runGit(t, clone, "config", "user.email", "clone@example.org")
	return clone, bare
}

func wantCode(t *testing.T, err error, code GitCode) {
	t.Helper()
	ge, ok := errors.AsType[*GitError](err)
	if !ok || ge.Code != code {
		t.Fatalf("error = %v, want code %q", err, code)
	}
}

func writeHook(t *testing.T, dir, name, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the hook is a POSIX shell script")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

var ada = CommitRequest{Name: "Ada Lovelace", Email: "ada@example.org"}

func TestCommitPreflightRefusesWithAReason(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, clone string)
		want  GitCode
	}{
		{"nothing changed", func(*testing.T, string) {}, CodeNothingToCommit},
		{"detached HEAD", func(t *testing.T, clone string) {
			runGit(t, clone, "checkout", "--detach", "HEAD")
			writeFile(t, filepath.Join(clone, "README.md"), "changed\n")
		}, CodeDetached},
		{"conflict", func(t *testing.T, clone string) {
			runGit(t, clone, "checkout", "-b", "other")
			writeFile(t, filepath.Join(clone, "README.md"), "other\n")
			runGit(t, clone, "commit", "-am", "other")
			runGit(t, clone, "checkout", "master")
			writeFile(t, filepath.Join(clone, "README.md"), "mine\n")
			runGit(t, clone, "commit", "-am", "mine")
			cmd := exec.Command("git", "merge", "other")
			cmd.Dir = clone
			_ = cmd.Run() // stops with a conflict
		}, CodeConflict},
		{"operation in progress", func(t *testing.T, clone string) {
			writeFile(t, filepath.Join(clone, "README.md"), "changed\n")
			if err := os.Mkdir(filepath.Join(clone, ".git", "rebase-merge"), 0o700); err != nil {
				t.Fatal(err)
			}
		}, CodeInProgress},
		{"partially staged", func(t *testing.T, clone string) {
			writeFile(t, filepath.Join(clone, "README.md"), "staged\n")
			runGit(t, clone, "add", "README.md")
			writeFile(t, filepath.Join(clone, "README.md"), "staged and more\n")
		}, CodePartiallyStaged},
		{"signing", func(t *testing.T, clone string) {
			writeFile(t, filepath.Join(clone, "README.md"), "changed\n")
			runGit(t, clone, "config", "commit.gpgsign", "true")
		}, CodeSigningNeedsInput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clone, _ := writeClone(t)
			tc.setup(t, clone)
			check, err := CommitPreflightContext(t.Context(), clone)
			if err != nil {
				t.Fatal(err)
			}
			if check.Blocked != tc.want {
				t.Fatalf("blocked = %q, want %q", check.Blocked, tc.want)
			}
			head := gitOut(t, clone, "rev-parse", "HEAD")
			_, err = CommitContext(t.Context(), clone, CommitRequest{Paths: []string{"README.md"}, Message: "x", Name: ada.Name, Email: ada.Email})
			wantCode(t, err, tc.want)
			if gitOut(t, clone, "rev-parse", "HEAD") != head {
				t.Fatal("a refused commit moved HEAD")
			}
		})
	}
}

func TestCommitPreflightListsFiles(t *testing.T) {
	clone, _ := writeClone(t)
	writeFile(t, filepath.Join(clone, "README.md"), "changed\n")
	writeFile(t, filepath.Join(clone, "new.txt"), "new\n")
	check, err := CommitPreflightContext(t.Context(), clone)
	if err != nil {
		t.Fatal(err)
	}
	want := []CommitFile{{Path: "README.md", Kind: "modified"}, {Path: "new.txt", Kind: "untracked"}}
	if check.Blocked != "" || check.Branch != "master" || !slices.Equal(check.Files, want) {
		t.Fatalf("check = %+v, want branch master and files %+v", check, want)
	}
}

func TestCommitSavesOnlyTheSelectionUnderTheGivenIdentity(t *testing.T) {
	clone, _ := writeClone(t)
	// The user's shell names someone else; the commit must not take it.
	t.Setenv("GIT_AUTHOR_NAME", "Shell Author")
	t.Setenv("GIT_COMMITTER_EMAIL", "shell@example.org")
	writeFile(t, filepath.Join(clone, "README.md"), "changed\n")
	writeFile(t, filepath.Join(clone, "keep.txt"), "not selected\n")
	writeFile(t, filepath.Join(clone, "new [1].txt"), "selected\n")
	message := "Añade el ñandú 🦤\n\nSegunda línea: 日本語\n- punto «uno»"

	req := ada
	req.Paths, req.Message = []string{"README.md", "new [1].txt"}, message
	hash, err := CommitContext(t.Context(), clone, req)
	if err != nil {
		t.Fatal(err)
	}
	if got := gitOut(t, clone, "rev-parse", "HEAD"); got != hash {
		t.Fatalf("returned %s, HEAD is %s", hash, got)
	}
	if got := gitOut(t, clone, "log", "-1", "--format=%an <%ae>|%cn <%ce>"); got != "Ada Lovelace <ada@example.org>|Ada Lovelace <ada@example.org>" {
		t.Errorf("author and committer = %q", got)
	}
	if got := gitOut(t, clone, "log", "-1", "--format=%B"); got != message {
		t.Errorf("message = %q, want %q", got, message)
	}
	if got := gitOut(t, clone, "show", "--format=", "--name-only", "HEAD"); got != "README.md\nnew [1].txt" {
		t.Errorf("files in the commit = %q", got)
	}
	if got := gitOut(t, clone, "status", "--porcelain"); got != "?? keep.txt" {
		t.Errorf("status after the commit = %q, want only the unselected file", got)
	}
}

func TestCommitKeepsARenameWhole(t *testing.T) {
	clone, _ := writeClone(t)
	runGit(t, clone, "mv", "README.md", "GUIDE.md")
	req := ada
	req.Paths, req.Message = []string{"GUIDE.md"}, "Rename the guide"
	if _, err := CommitContext(t.Context(), clone, req); err != nil {
		t.Fatal(err)
	}
	if got := gitOut(t, clone, "status", "--porcelain"); got != "" {
		t.Errorf("status after the rename = %q, want clean", got)
	}
}

func TestCommitRefusesAStaleSelection(t *testing.T) {
	clone, _ := writeClone(t)
	writeFile(t, filepath.Join(clone, "README.md"), "changed\n")
	for name, req := range map[string]CommitRequest{
		"unknown path":   {Paths: []string{"gone.txt"}, Message: "x", Name: ada.Name, Email: ada.Email},
		"no selection":   {Message: "x", Name: ada.Name, Email: ada.Email},
		"empty message":  {Paths: []string{"README.md"}, Message: " \n", Name: ada.Name, Email: ada.Email},
		"no identity":    {Paths: []string{"README.md"}, Message: "x"},
		"repeated paths": {Paths: []string{"README.md", "README.md"}, Message: "x", Name: ada.Name, Email: ada.Email},
	} {
		want := map[string]GitCode{"unknown path": CodeSelectionChanged, "no selection": CodeNothingSelected, "empty message": CodeEmptyMessage,
			"no identity": CodeUnverifiedIdentity, "repeated paths": CodeSelectionChanged}[name]
		t.Run(name, func(t *testing.T) {
			_, err := CommitContext(t.Context(), clone, req)
			wantCode(t, err, want)
		})
	}
}

func TestCommitHookRejectionLeavesNoCommitAndNoSecret(t *testing.T) {
	clone, _ := writeClone(t)
	writeHook(t, filepath.Join(clone, ".git", "hooks"), "pre-commit", "echo 'token ghp_abcdefghijklmnopqrstuvwxyz0123456789' >&2\nexit 1\n")
	writeFile(t, filepath.Join(clone, "new.txt"), "new\n")
	head := gitOut(t, clone, "rev-parse", "HEAD")

	req := ada
	req.Paths, req.Message = []string{"new.txt"}, "Add a file"
	_, err := CommitContext(t.Context(), clone, req)
	wantCode(t, err, CodeHookRejected)
	if strings.Contains(err.Error(), "ghp_") || strings.Contains(err.Error(), "token") {
		t.Errorf("the error repeats the hook's output: %v", err)
	}
	if gitOut(t, clone, "rev-parse", "HEAD") != head {
		t.Error("a rejected commit moved HEAD")
	}
	if got := gitOut(t, clone, "status", "--porcelain"); got != "?? new.txt" {
		t.Errorf("status = %q, want the new file unstaged again", got)
	}
}

func TestCommitNeverWaitsForASigner(t *testing.T) {
	clone, _ := writeClone(t)
	// A signer that waits as a pinentry would: the commit must not start it.
	signer := filepath.Join(t.TempDir(), "signer")
	writeHook(t, filepath.Dir(signer), "signer", "sleep 30\n")
	runGit(t, clone, "config", "gpg.program", signer)
	writeFile(t, filepath.Join(clone, "README.md"), "changed\n")

	for _, how := range []string{"config", "environment"} {
		t.Run(how, func(t *testing.T) {
			if how == "config" {
				runGit(t, clone, "config", "commit.gpgsign", "true")
				t.Cleanup(func() { runGit(t, clone, "config", "--unset", "commit.gpgsign") })
			} else {
				t.Setenv("GIT_CONFIG_PARAMETERS", "'commit.gpgsign'='true'")
			}
			start := time.Now()
			req := ada
			req.Paths, req.Message = []string{"README.md"}, "Signed?"
			_, err := CommitContext(t.Context(), clone, req)
			wantCode(t, err, CodeSigningNeedsInput)
			if time.Since(start) > 10*time.Second {
				t.Errorf("the refusal took %v", time.Since(start))
			}
		})
	}
}

// pushClone is a clone with one new saved version that origin lacks.
func pushClone(t *testing.T) (clone, bare string) {
	t.Helper()
	clone, bare = writeClone(t)
	writeFile(t, filepath.Join(clone, "work.txt"), "work\n")
	runGit(t, clone, "add", "work.txt")
	runGit(t, clone, "commit", "-m", "work")
	return clone, bare
}

// otherClone publishes a version to bare from a second clone.
func otherClone(t *testing.T, bare string) {
	t.Helper()
	other := filepath.Join(t.TempDir(), "other")
	runGit(t, filepath.Dir(other), "clone", bare, other)
	runGit(t, other, "config", "user.name", "Other")
	runGit(t, other, "config", "user.email", "other@example.org")
	writeFile(t, filepath.Join(other, "theirs.txt"), "theirs\n")
	runGit(t, other, "add", "theirs.txt")
	runGit(t, other, "commit", "-m", "theirs")
	runGit(t, other, "push", "origin", "master")
}

func TestPushPublishesOnlyWhenAheadAfterAFreshFetch(t *testing.T) {
	t.Run("ahead", func(t *testing.T) {
		clone, bare := pushClone(t)
		if err := PushContext(t.Context(), clone, false); err != nil {
			t.Fatal(err)
		}
		if gitOut(t, bare, "rev-parse", "master") != gitOut(t, clone, "rev-parse", "HEAD") {
			t.Error("origin did not receive the version")
		}
		wantCode(t, PushContext(t.Context(), clone, false), CodeNothingToPush)
	})
	t.Run("diverged since the last fetch", func(t *testing.T) {
		clone, bare := pushClone(t)
		otherClone(t, bare) // the clone's own status still says only ahead
		before := gitOut(t, bare, "rev-parse", "master")
		wantCode(t, PushContext(t.Context(), clone, false), CodeDiverged)
		if gitOut(t, bare, "rev-parse", "master") != before {
			t.Error("a diverged branch was pushed")
		}
	})
	t.Run("behind", func(t *testing.T) {
		clone, bare := writeClone(t)
		otherClone(t, bare)
		wantCode(t, PushContext(t.Context(), clone, false), CodeBehind)
	})
	t.Run("detached", func(t *testing.T) {
		clone, _ := pushClone(t)
		runGit(t, clone, "checkout", "--detach", "HEAD")
		wantCode(t, PushContext(t.Context(), clone, false), CodeDetached)
	})
	t.Run("upstream gone", func(t *testing.T) {
		clone, bare := pushClone(t)
		runGit(t, clone, "checkout", "-b", "topic")
		runGit(t, clone, "push", "-u", "origin", "topic")
		runGit(t, bare, "branch", "-D", "topic")
		wantCode(t, PushContext(t.Context(), clone, false), CodeUpstreamGone)
	})
}

func TestPushWithoutUpstreamWaitsForConfirmation(t *testing.T) {
	clone, bare := pushClone(t)
	runGit(t, clone, "checkout", "-b", "topic")
	wantCode(t, PushContext(t.Context(), clone, false), CodeNoUpstream)
	if out := gitOut(t, bare, "branch", "--list", "topic"); out != "" {
		t.Fatal("the branch was published before the user agreed")
	}
	if err := PushContext(t.Context(), clone, true); err != nil {
		t.Fatal(err)
	}
	if gitOut(t, bare, "rev-parse", "topic") != gitOut(t, clone, "rev-parse", "HEAD") {
		t.Error("origin did not receive the branch")
	}
	if got := gitOut(t, clone, "rev-parse", "--abbrev-ref", "topic@{upstream}"); got != "origin/topic" {
		t.Errorf("upstream = %q, want origin/topic", got)
	}
}

func TestPushRejectionsHaveTheirOwnCode(t *testing.T) {
	for _, tc := range []struct {
		name, hook string
		want       GitCode
	}{
		{"protected branch", "echo 'error: GH006: Protected branch update failed for refs/heads/master.' >&2\nexit 1\n", CodeProtectedBranch},
		{"no write permission", "echo 'Permission to owner/repo.git denied to reader.' >&2\nexit 1\n", CodePushDenied},
		{"server hook", "echo 'policy says no: token ghp_abcdefghijklmnopqrstuvwxyz0123456789' >&2\nexit 1\n", CodeHookRejected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clone, bare := pushClone(t)
			writeHook(t, filepath.Join(bare, "hooks"), "pre-receive", tc.hook)
			err := PushContext(t.Context(), clone, false)
			wantCode(t, err, tc.want)
			if text := err.Error(); strings.Contains(text, "ghp_") || strings.Contains(text, "remote:") || strings.Contains(text, bare) {
				t.Errorf("the error repeats the server's output: %s", text)
			}
		})
	}
}

func TestPushCodeReadsEachProvider(t *testing.T) {
	for text, want := range map[string]GitCode{
		"remote: error: GH006: Protected branch update failed for refs/heads/main.":                         CodeProtectedBranch,
		"remote: GitLab: You are not allowed to push code to protected branches on this project.":           CodeProtectedBranch,
		"remote: error: Not allowed to push to protected branch main":                                       CodeProtectedBranch,
		"remote: Permission denied to update branch main.":                                                  CodeProtectedBranch,
		"remote: Permission to owner/repo.git denied to reader.\nfatal: ... returned error: 403":            CodePushDenied,
		"remote: Write access to repository not granted.\nfatal: ... The requested URL returned error: 403": CodePushDenied,
		"ERROR: The key you are authenticating with has been marked as read only.":                          CodePushDenied,
		"remote: You are not allowed to push code to this project.":                                         CodePushDenied,
		"remote: User permission denied for writing.":                                                       CodePushDenied,
		" ! [remote rejected] main -> main (pre-receive hook declined)":                                     CodeHookRejected,
		" ! [rejected]        main -> main (fetch first)":                                                   CodeNotFastForward,
		" ! [rejected]        main -> main (non-fast-forward)":                                              CodeNotFastForward,
		"fatal: unable to access: Could not resolve host: example.org":                                      "",
	} {
		if got := pushCode(strings.ToLower(text)); got != want {
			t.Errorf("pushCode(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestPushErrorHoldsNoCredential(t *testing.T) {
	clone, _ := pushClone(t)
	runGit(t, clone, "remote", "set-url", "origin", "https://reader:s3cret-canary@127.0.0.1:9/owner/repo.git")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	err := PushContext(ctx, clone, false)
	if err == nil {
		t.Fatal("the push reached an address nobody serves")
	}
	if text := err.Error(); strings.Contains(text, "s3cret") || strings.Contains(text, "127.0.0.1") || strings.Contains(text, "reader") {
		t.Errorf("the error holds the URL: %s", text)
	}
}

func TestCommitAndPushNeverForceSkipHooksOrPrompt(t *testing.T) {
	clone, _ := writeClone(t)
	runGit(t, clone, "checkout", "-b", "topic")
	writeFile(t, filepath.Join(clone, "new.txt"), "new\n")
	rec := &recordingRunner{}
	SetRunnerForTest(t, rec)

	req := ada
	req.Paths, req.Message = []string{"new.txt"}, "Add"
	if _, err := CommitContext(t.Context(), clone, req); err != nil {
		t.Fatal(err)
	}
	wantCode(t, PushContext(t.Context(), clone, false), CodeNoUpstream)
	if err := PushContext(t.Context(), clone, true); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(clone, "new.txt"), "more\n")
	req.Paths = []string{"new.txt"}
	if _, err := CommitContext(t.Context(), clone, req); err != nil {
		t.Fatal(err)
	}
	if err := PushContext(t.Context(), clone, false); err != nil {
		t.Fatal(err)
	}

	var ops []string
	for _, r := range rec.requests {
		op := opName(r.Args)
		ops = append(ops, op)
		for _, arg := range r.Args {
			if arg == "--force" || arg == "-f" || strings.HasPrefix(arg, "--force-with-lease") || arg == "--no-verify" || arg == "-n" ||
				(op == "push" && strings.HasPrefix(arg, "+")) {
				t.Errorf("git %v carries %q", r.Args, arg)
			}
		}
		if r.Env != NonInteractive || r.EnvExact != nil {
			t.Errorf("git %v does not run noninteractive", r.Args)
		}
		env := r.environ()
		for _, want := range []string{"GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "GIT_ASKPASS="} {
			if !slices.Contains(env, want) {
				t.Errorf("git %v runs without %s", r.Args, want)
			}
		}
	}
	for _, want := range []string{"commit", "fetch", "push"} {
		if !slices.Contains(ops, want) {
			t.Errorf("the flows never ran git %s: %v", want, ops)
		}
	}
}
