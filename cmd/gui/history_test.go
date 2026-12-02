package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LuisPalacios/gitbox/pkg/config"
	"github.com/LuisPalacios/gitbox/pkg/git"
)

func TestGetRepoHistory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "global.gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "0")
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(git.GitBin(), args...)
		cmd.Dir = dir
		cmd.Env = git.Environ()
		git.HideWindow(cmd)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "--initial-branch=main")
	run("config", "user.name", "Test Author")
	run("config", "user.email", "test@example.invalid")
	run("commit", "--allow-empty", "-m", "First")
	run("commit", "--allow-empty", "-m", "Second")
	head := run("rev-parse", "HEAD")
	a := newTestApp(
		withCfg(&config.Config{Sources: map[string]config.Source{
			"account-a": {Repos: map[string]config.Repo{"org/repo": {CloneFolder: dir}}},
		}}),
		withRefreshClosed(),
	)

	page, err := a.GetRepoHistory("account-a", "org/repo", "")
	if err != nil || len(page.Rows) != 2 || page.Rows[0].Hash != head || page.Rows[0].Subject != "Second" || page.Head != "main" || page.Next != "" {
		t.Fatalf("page = %+v, %v", page, err)
	}

	if _, err := a.GetRepoHistory("account-a", "org/other", ""); toUserError(err).Code != "config.not_found" {
		t.Errorf("missing clone: %v", err)
	}
	// A cursor the reader did not write is refused, and the refusal does
	// not repeat it.
	const forged = "eyJ2IjoxLCJ0IjpbIi0tb3V0cHV0PS90bXAveCJdLCJzIjowfQ"
	_, err = a.GetRepoHistory("account-a", "org/repo", forged)
	if ue := toUserError(err); err == nil || ue.Hint != "error.git.unknown" || strings.Contains(userMsg(err), forged) || strings.Contains(userMsg(err), "--output") {
		t.Errorf("forged cursor: %v (%+v)", err, ue)
	}
}
