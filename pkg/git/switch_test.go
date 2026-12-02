package git

import (
	"os"
	"path/filepath"
	"testing"
)

// switchRepo is a clone on master with a local branch "feature" two files
// ahead, and a remote branch "origin/topic" with no local branch.
func switchRepo(t *testing.T) string {
	t.Helper()
	clone, bare := initTestRepo(t)
	runGit(t, clone, "switch", "-c", "feature")
	writeFile(t, filepath.Join(clone, "a.txt"), "a\n")
	writeFile(t, filepath.Join(clone, "b.txt"), "b\n")
	runGit(t, clone, "add", "a.txt", "b.txt")
	runGit(t, clone, "commit", "-m", "feature work")
	runGit(t, clone, "switch", "master")

	other := filepath.Join(t.TempDir(), "other")
	runGit(t, filepath.Dir(other), "clone", bare, other)
	runGit(t, other, "config", "user.name", "Test")
	runGit(t, other, "config", "user.email", "test@test.com")
	runGit(t, other, "switch", "-c", "topic")
	writeFile(t, filepath.Join(other, "topic.txt"), "t\n")
	runGit(t, other, "add", "topic.txt")
	runGit(t, other, "commit", "-m", "topic work")
	runGit(t, other, "push", "origin", "topic")
	runGit(t, clone, "fetch", "origin")
	return clone
}

func TestSwitchBranchOnACleanTreeAndBack(t *testing.T) {
	clone := switchRepo(t)
	check, err := PreviewSwitch(t.Context(), clone, "feature", false)
	if err != nil || check != (SwitchCheck{Branch: "feature"}) {
		t.Fatalf("preview = %+v, %v; want available", check, err)
	}
	res, err := SwitchBranch(t.Context(), clone, "feature", false)
	if err != nil || res.Check.Block != "" || res.Previous != "master" || res.Files != 2 {
		t.Fatalf("switch = %+v, %v; want feature from master with 2 files", res, err)
	}
	if got := gitOut(t, clone, "branch", "--show-current"); got != "feature" {
		t.Fatalf("on %q after the switch", got)
	}
	// Go back is the same switch to the previous branch.
	back, err := SwitchBranch(t.Context(), clone, res.Previous, false)
	if err != nil || back.Check.Block != "" || back.Previous != "feature" || back.Files != 2 {
		t.Fatalf("go back = %+v, %v", back, err)
	}
	if got := gitOut(t, clone, "branch", "--show-current"); got != "master" {
		t.Fatalf("on %q after going back", got)
	}
}

func TestSwitchRemoteOnlyBranchMakesATrackingBranch(t *testing.T) {
	clone := switchRepo(t)
	check, err := PreviewSwitch(t.Context(), clone, "origin/topic", true)
	if err != nil || check != (SwitchCheck{Branch: "topic"}) {
		t.Fatalf("preview = %+v, %v; want available as topic", check, err)
	}
	res, err := SwitchBranch(t.Context(), clone, "origin/topic", true)
	if err != nil || res.Check.Block != "" || res.Check.Branch != "topic" || res.Files != 1 {
		t.Fatalf("switch = %+v, %v", res, err)
	}
	if got := gitOut(t, clone, "branch", "--show-current"); got != "topic" {
		t.Fatalf("on %q", got)
	}
	if got := gitOut(t, clone, "rev-parse", "--abbrev-ref", "topic@{upstream}"); got != "origin/topic" {
		t.Fatalf("topic tracks %q, want origin/topic", got)
	}
	// Now the remote branch has its local branch, and origin/master has
	// master: the switch belongs to the local one.
	for branch, want := range map[string]SwitchBlock{"origin/topic": SwitchCurrent, "origin/master": SwitchLocalExists} {
		if check, err := PreviewSwitch(t.Context(), clone, branch, true); err != nil || check.Block != want {
			t.Errorf("%s: preview = %+v, %v; want %q", branch, check, err, want)
		}
	}
}

func TestSwitchRefusals(t *testing.T) {
	head := func(t *testing.T, clone string) string { return gitOut(t, clone, "rev-parse", "HEAD") }
	for _, tc := range []struct {
		name    string
		prepare func(t *testing.T, clone string)
		branch  string
		remote  bool
		want    SwitchCheck
	}{
		{name: "current", branch: "master", want: SwitchCheck{Block: SwitchCurrent, Branch: "master"}},
		{name: "missing", branch: "nope", want: SwitchCheck{Block: SwitchGone, Branch: "nope"}},
		{name: "option-like", branch: "--orphan", want: SwitchCheck{Block: SwitchGone, Branch: "--orphan"}},
		{name: "no remote owns it", branch: "nowhere/x", remote: true, want: SwitchCheck{Block: SwitchGone}},
		{name: "changed and new files", branch: "feature", want: SwitchCheck{Block: SwitchDirty, Branch: "feature", Changes: 2},
			prepare: func(t *testing.T, clone string) {
				writeFile(t, filepath.Join(clone, "README.md"), "changed\n")
				writeFile(t, filepath.Join(clone, "new.txt"), "new\n")
			}},
		{name: "operation in progress", branch: "feature", want: SwitchCheck{Block: SwitchInProgress, Branch: "feature"},
			prepare: func(t *testing.T, clone string) {
				if err := os.Mkdir(filepath.Join(clone, ".git", "rebase-merge"), 0o700); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "conflicts", branch: "feature", want: SwitchCheck{Block: SwitchConflict, Branch: "feature"},
			prepare: func(t *testing.T, clone string) {
				runGit(t, clone, "switch", "-c", "clash")
				writeFile(t, filepath.Join(clone, "README.md"), "clash\n")
				runGit(t, clone, "commit", "-am", "clash")
				runGit(t, clone, "switch", "master")
				writeFile(t, filepath.Join(clone, "README.md"), "mine\n")
				runGit(t, clone, "commit", "-am", "mine")
				cmd := []string{"merge", "clash"}
				if _, err := outputContext(t.Context(), clone, cmd...); err == nil {
					t.Fatal("the merge did not conflict")
				}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clone := switchRepo(t)
			if tc.prepare != nil {
				tc.prepare(t, clone)
			}
			check, err := PreviewSwitch(t.Context(), clone, tc.branch, tc.remote)
			if err != nil || check != tc.want {
				t.Fatalf("preview = %+v, %v; want %+v", check, err, tc.want)
			}
			before := head(t, clone)
			res, err := SwitchBranch(t.Context(), clone, tc.branch, tc.remote)
			if err != nil || res.Check != tc.want || res.Files != 0 || res.Previous != "" {
				t.Fatalf("switch = %+v, %v; want refused with %+v", res, err, tc.want)
			}
			if head(t, clone) != before || gitOut(t, clone, "branch", "--show-current") != "master" {
				t.Fatal("a refused switch moved the clone")
			}
		})
	}
}

func TestSwitchRefusesABranchOutInAnotherWorktree(t *testing.T) {
	clone := switchRepo(t)
	work := filepath.Join(t.TempDir(), "linked")
	runGit(t, clone, "worktree", "add", work, "feature")
	check, err := PreviewSwitch(t.Context(), clone, "feature", false)
	if err != nil || check.Block != SwitchWorktree || check.Branch != "feature" {
		t.Fatalf("preview = %+v, %v; want refused for the worktree", check, err)
	}
	got, _ := filepath.EvalSymlinks(check.Worktree)
	want, _ := filepath.EvalSymlinks(work)
	if got != want {
		t.Errorf("worktree = %q, want %q", check.Worktree, work)
	}
	if res, err := SwitchBranch(t.Context(), clone, "feature", false); err != nil || res.Check.Block != SwitchWorktree {
		t.Fatalf("switch = %+v, %v", res, err)
	}
}

// The switch checks again right before git: a tree that changed after the
// menu said yes is refused with the reason it has now.
func TestSwitchChecksAgainBeforeGit(t *testing.T) {
	clone := switchRepo(t)
	if check, err := PreviewSwitch(t.Context(), clone, "feature", false); err != nil || check.Block != "" {
		t.Fatalf("preview = %+v, %v", check, err)
	}
	writeFile(t, filepath.Join(clone, "README.md"), "edited meanwhile\n")
	res, err := SwitchBranch(t.Context(), clone, "feature", false)
	if err != nil || res.Check.Block != SwitchDirty || res.Check.Changes != 1 {
		t.Fatalf("switch = %+v, %v; want refused as dirty", res, err)
	}
	if got := gitOut(t, clone, "branch", "--show-current"); got != "master" {
		t.Fatalf("on %q", got)
	}
}
