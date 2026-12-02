package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/LuisPalacios/gitbox/pkg/git"
	"github.com/LuisPalacios/gitbox/pkg/provider"
	"github.com/LuisPalacios/gitbox/pkg/status"
)

// writeSide is a host whose clone of org/repo can save and publish: the
// account acct names Alice <a@e>, and its origin leads to a bare upstream
// on disk.
func writeSide(t *testing.T) (b Backend, side repoSide, clone string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GITBOX_TOKEN_ACCT", "commit-test-token-value")
	provider.SetDoerForTest(t, repoProvider{})
	side = repoHost(t, "http://"+ln.Addr().String())
	h := newServerApp(side.path)
	h.events = side.events
	h.be().Init(context.Background())
	t.Cleanup(h.closeSession)
	cfg := loadConfig(t, side.path)
	clone = status.RepoPath(cfg, "acct", "org/repo", cfg.Sources["acct"].Repos["org/repo"])
	return localBackend{h.localSession}, side, clone
}

func gitText(t *testing.T, dir string, args ...string) string {
	t.Helper()
	res, err := git.Run(t.Context(), git.Request{Dir: dir, Args: args})
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(res.Stdout))
}

func TestCommitAndPushOnTheHappyPath(t *testing.T) {
	b, side, clone := writeSide(t)
	// The clone and the shell name someone else; the commit names the
	// account.
	gitText(t, clone, "config", "user.name", "Someone Else")
	if err := os.WriteFile(filepath.Join(clone, "notes.txt"), []byte("hola\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clone, "scratch.txt"), []byte("not today\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// The clone overrides the account's name: the plan says so.
	plan := b.GetCommitPlan("acct", "org/repo")
	if plan.Problem != nil || plan.Blocked != string(git.CodeUnverifiedIdentity) || plan.Name != "Alice" || plan.Email != "a@e" || len(plan.Files) != 2 {
		t.Fatalf("plan with an overridden name = %+v", plan)
	}
	// The commit repairs the clone first, then saves under the account.
	message := "Guarda las notas\n\nSegunda línea, ñ y 日本"
	result := b.CommitChanges("acct", "org/repo", []string{"notes.txt"}, message)
	if result.Problem != nil || len(result.Hash) != 40 {
		t.Fatalf("commit = %+v", result)
	}
	if got := gitText(t, clone, "log", "-1", "--format=%an <%ae>|%cn <%ce>|%B"); got != "Alice <a@e>|Alice <a@e>|"+message {
		t.Errorf("saved version = %q", got)
	}
	if got := gitText(t, clone, "status", "--porcelain"); got != "?? scratch.txt" {
		t.Errorf("status = %q, want the unselected file left alone", got)
	}
	// The window takes a clone's new status from status:updated: it drops a
	// status:one that does not close a pull it started.
	waitStatus(t, side.events, func(row StatusResult) bool { return row.Ahead == 1 && row.Modified == 0 })

	upstream := filepath.Join(side.dir, "up", "org", "repo.git")
	if res := b.PushBranch("acct", "org/repo", false); res.Problem != nil {
		t.Fatalf("push = %+v", res.Problem)
	}
	waitStatus(t, side.events, func(row StatusResult) bool { return row.Ahead == 0 })
	if gitText(t, upstream, "rev-parse", "main") != result.Hash {
		t.Error("the upstream did not receive the version")
	}
	if res := b.PushBranch("acct", "org/repo", false); res.Problem == nil || res.Problem.Code != "git.nothing_to_push" || res.Problem.Hint != "error.git.nothing_to_push" {
		t.Errorf("second push = %+v, want git.nothing_to_push", res.Problem)
	}
}

func TestCommitRefusalsReachTheWindowAsCodes(t *testing.T) {
	b, _, clone := writeSide(t)
	if res := b.CommitChanges("acct", "org/repo", []string{"notes.txt"}, "x"); res.Problem == nil || res.Problem.Hint != "error.git.nothing_to_commit" {
		t.Errorf("nothing to save = %+v", res.Problem)
	}
	gitText(t, clone, "checkout", "-q", "--detach", "HEAD")
	if err := os.WriteFile(filepath.Join(clone, "notes.txt"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if plan := b.GetCommitPlan("acct", "org/repo"); plan.Blocked != string(git.CodeDetached) {
		t.Errorf("detached plan = %+v", plan)
	}
	if res := b.PushBranch("acct", "org/repo", true); res.Problem == nil || res.Problem.Code != "git.detached" {
		t.Errorf("detached push = %+v", res.Problem)
	}
	if res := b.CommitChanges("acct", "org/other", nil, "x"); res.Problem == nil || res.Problem.Code != "config.not_found" {
		t.Errorf("missing clone = %+v", res.Problem)
	}
}

// TestPushProblemHoldsNoCredential: a push whose origin carries a
// credential fails with a code and no trace of the URL.
func TestPushProblemHoldsNoCredential(t *testing.T) {
	b, _, clone := writeSide(t)
	if err := os.WriteFile(filepath.Join(clone, "notes.txt"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if res := b.CommitChanges("acct", "org/repo", []string{"notes.txt"}, "x"); res.Problem != nil {
		t.Fatal(res.Problem)
	}
	const secret = "s3cret-push-canary"
	gitText(t, clone, "config", "remote.origin.pushurl", "https://alice:"+secret+"@127.0.0.1:9/org/repo.git")
	res := b.PushBranch("acct", "org/repo", false)
	if res.Problem == nil || res.Problem.Code != "git.offline" {
		t.Fatalf("push to an address nobody serves = %+v, want git.offline", res.Problem)
	}
	for _, text := range []string{res.Problem.Detail, res.Problem.String(), res.Problem.Code, res.Problem.Hint} {
		if strings.Contains(text, secret) || strings.Contains(text, "127.0.0.1:9") {
			t.Errorf("the problem holds the URL: %q", text)
		}
	}
}

// TestRemoteWritesFollowTheHost: a writable host saves and publishes for a
// remote window, which takes the writes as mutations; a read-only host
// greets the window as such, so its session offers no GitWrites, and
// refuses both if they come anyway.
func TestRemoteWritesFollowTheHost(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		t.Run(map[bool]string{false: "writable", true: "read-only"}[readOnly], func(t *testing.T) {
			_, side, clone := writeSide(t)
			link := serveRemoteWith(t, side.path, nil, func(h *headlessShell) { h.readOnly = readOnly })
			window := newTestApp(withBackend(link.Remote))
			if got := window.activeSession().capabilities().GitWrites; got == readOnly {
				t.Fatalf("GitWrites = %v on a host with readOnly %v", got, readOnly)
			}
			if err := os.WriteFile(filepath.Join(clone, "notes.txt"), []byte("x\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			head := gitText(t, clone, "rev-parse", "HEAD")
			saved := link.Remote.CommitChanges("acct", "org/repo", []string{"notes.txt"}, "Save the notes")
			pushed := link.Remote.PushBranch("acct", "org/repo", false)
			if readOnly {
				if saved.Problem == nil || saved.Problem.Code != "remote.read_only" || pushed.Problem == nil || pushed.Problem.Code != "remote.read_only" {
					t.Fatalf("read-only host: commit %+v, push %+v", saved.Problem, pushed.Problem)
				}
				if gitText(t, clone, "rev-parse", "HEAD") != head {
					t.Fatal("HEAD moved on a read-only host")
				}
				return
			}
			if saved.Problem != nil || pushed.Problem != nil {
				t.Fatalf("writable host: commit %+v, push %+v", saved.Problem, pushed.Problem)
			}
			upstream := filepath.Join(side.dir, "up", "org", "repo.git")
			if gitText(t, upstream, "rev-parse", "main") != saved.Hash || gitText(t, clone, "log", "-1", "--format=%an <%ae>") != "Alice <a@e>" {
				t.Fatal("the host did not save and publish under the account")
			}
		})
	}
}

// waitStatus waits for a status:updated, sent after the call, whose row of
// org/repo passes ok, and then forgets the events seen so far.
func waitStatus(t *testing.T, events *recordingSink, ok func(StatusResult) bool) {
	t.Helper()
	waitUntil(t, "the clone's new status", func() bool {
		return slices.ContainsFunc(events.named("status:updated"), func(e recordedEvent) bool {
			rows, _ := e.args[0].([]StatusResult)
			return slices.ContainsFunc(rows, func(row StatusResult) bool { return row.Repo == "org/repo" && ok(row) })
		})
	})
	events.mu.Lock()
	events.events = nil
	events.mu.Unlock()
}
