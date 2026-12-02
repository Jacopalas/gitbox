package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LuisPalacios/gitbox/pkg/config"
	"github.com/LuisPalacios/gitbox/pkg/git"
)

// switchClone is a clone on main with a local branch feature that adds one
// file, tracked as account-a's org/repo.
func switchClone(t *testing.T) (string, *config.Config) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "global.gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "0")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg")) // the switch repairs the clone first
	clone := filepath.Join(dir, "clone")
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(git.GitBin(), args...)
		cmd.Dir = dir
		if _, err := os.Stat(clone); err == nil {
			cmd.Dir = clone
		}
		cmd.Env = git.Environ()
		git.HideWindow(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "--initial-branch=main", clone)
	run("config", "user.name", "Test Author")
	run("config", "user.email", "test@example.invalid")
	run("commit", "--allow-empty", "-m", "First")
	run("switch", "-c", "feature")
	if err := os.WriteFile(filepath.Join(clone, "new.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "new.txt")
	run("commit", "-m", "Feature")
	run("switch", "main")
	return clone, &config.Config{
		Accounts: map[string]config.Account{"acct": {Provider: "github", URL: "https://example.invalid", Username: "user-a",
			Name: "Test Author", Email: "test@example.invalid"}},
		Sources: map[string]config.Source{
			"account-a": {Account: "acct", Repos: map[string]config.Repo{"org/repo": {CloneFolder: clone}}},
		},
	}
}

func currentBranch(t *testing.T, clone string) string {
	t.Helper()
	branch, err := git.CurrentBranch(clone)
	if err != nil {
		t.Fatal(err)
	}
	return branch
}

func TestSwitchBranchRoute(t *testing.T) {
	clone, cfg := switchClone(t)
	sink := &recordingSink{}
	a := newTestApp(withCfg(cfg), withEvents(sink))
	t.Cleanup(a.closeSession) // the status pass the switch asks for

	check, err := a.PreviewSwitch("account-a", "org/repo", "feature", false)
	if err != nil || check != (git.SwitchCheck{Branch: "feature"}) {
		t.Fatalf("preview = %+v, %v", check, err)
	}
	res, err := a.SwitchBranch("account-a", "org/repo", "feature", false)
	if err != nil || res.Check.Block != "" || res.Previous != "main" || res.Files != 1 {
		t.Fatalf("switch = %+v, %v", res, err)
	}
	if got := currentBranch(t, clone); got != "feature" {
		t.Fatalf("on %q", got)
	}
	// The window learns the clone's new branch, which moves You are here.
	published := waitNamed(t, sink, "status:updated", 1)
	if !strings.Contains(asJSON(t, published[0].args), `"branch":"feature"`) {
		t.Fatalf("status:updated = %+v", published)
	}

	// A dirty tree is refused with its reason, and the clone stays.
	if err := os.WriteFile(filepath.Join(clone, "new.txt"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = a.SwitchBranch("account-a", "org/repo", "main", false)
	if err != nil || res.Check != (git.SwitchCheck{Block: git.SwitchDirty, Branch: "main", Changes: 1}) {
		t.Fatalf("dirty switch = %+v, %v", res, err)
	}
	if got := currentBranch(t, clone); got != "feature" {
		t.Fatalf("a refused switch moved the clone to %q", got)
	}

	for _, call := range []func() error{
		func() error { _, err := a.PreviewSwitch("account-a", "org/other", "main", false); return err },
		func() error { _, err := a.SwitchBranch("account-a", "org/other", "main", false); return err },
	} {
		if err := call(); toUserError(err).Code != "config.not_found" {
			t.Errorf("missing clone: %v", err)
		}
	}
}

// A read-only host refuses the switch and the session it shows offers no
// Git writes.
func TestSwitchBranchRefusedReadOnly(t *testing.T) {
	clone, cfg := switchClone(t)
	ro := newTestApp(withCfg(cfg), withReadOnly())
	if _, err := ro.SwitchBranch("account-a", "org/repo", "feature", false); !codeIs(err, "read_only") {
		t.Errorf("read-only host: %v", err)
	}
	if got := currentBranch(t, clone); got != "main" {
		t.Fatalf("a read-only host switched to %q", got)
	}
}

// A remote session switches on a writable host: the host runs the switch,
// and its status pass reaches the window with the clone's new branch. A
// read-only host greets the window as such, so the session offers no Git
// writes, and refuses the switch if it comes anyway.
func TestSwitchBranchOnARemoteHost(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		t.Run(map[bool]string{false: "writable", true: "read-only"}[readOnly], func(t *testing.T) {
			clone, _ := switchClone(t)
			path := seedConfig(t, "gitbox.json", func(c *config.Config) {
				src := c.Sources["acct"]
				src.Repos = map[string]config.Repo{"org/repo": {CloneFolder: clone}}
				c.Sources["acct"] = src
			})
			link := serveRemoteWith(t, path, nil, func(h *headlessShell) { h.readOnly = readOnly })
			window := newTestApp(withBackend(link.Remote))
			if got := window.activeSession().capabilities().GitWrites; got == readOnly {
				t.Fatalf("GitWrites = %v on a host with readOnly %v", got, readOnly)
			}
			check, err := link.Remote.PreviewSwitch("acct", "org/repo", "feature", false)
			if err != nil || check != (git.SwitchCheck{Branch: "feature"}) {
				t.Fatalf("preview = %+v, %v", check, err)
			}
			res, err := link.Remote.SwitchBranch("acct", "org/repo", "feature", false)
			if readOnly {
				if !codeIs(err, "read_only") || currentBranch(t, clone) != "main" {
					t.Fatalf("read-only host: %+v, %v, on %q", res, err, currentBranch(t, clone))
				}
				return
			}
			if err != nil || res.Previous != "main" || res.Files != 1 || currentBranch(t, clone) != "feature" {
				t.Fatalf("switch = %+v, %v, on %q", res, err, currentBranch(t, clone))
			}
			updated := waitNamed(t, link.Events, "status:updated", 1)
			if !strings.Contains(asJSON(t, updated[len(updated)-1].args), `"branch":"feature"`) {
				t.Fatalf("status:updated = %+v", updated)
			}
		})
	}
}
