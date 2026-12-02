package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/LuisPalacios/gitbox/pkg/config"
	"github.com/LuisPalacios/gitbox/pkg/git"
	"github.com/LuisPalacios/gitbox/pkg/identity"
	"github.com/LuisPalacios/gitbox/pkg/status"
)

// Save and publish on the happy path (#550): a commit under the account's
// verified identity and a plain push of the current branch. Anything else
// stays in the terminal or the editor. A gitbox-server serves both, as it
// serves a pull; a read-only host refuses them, and its session offers no
// GitWrites, so the window refuses them first.

// CommitPlanDTO is what the save panel shows before a commit: who the
// commit names, the branch, the files it can take and, when Gitbox would
// not start it, the code that says why (error.git.<blocked>).
type CommitPlanDTO struct {
	Account string           `json:"account"`
	Name    string           `json:"name"`
	Email   string           `json:"email"`
	Branch  string           `json:"branch"`
	Blocked string           `json:"blocked,omitempty"`
	Files   []git.CommitFile `json:"files"`
	Problem *ProblemDTO      `json:"problem,omitempty"`
}

// CommitResultDTO is the outcome of a commit: the new version's hash, or
// why there is none.
type CommitResultDTO struct {
	Hash    string      `json:"hash,omitempty"`
	Problem *ProblemDTO `json:"problem,omitempty"`
}

// PushResultDTO is the outcome of a push: nothing when it published, or
// why it did not. A no_upstream problem asks the window to confirm.
type PushResultDTO struct {
	Problem *ProblemDTO `json:"problem,omitempty"`
}

// GetCommitPlan reads a clone for the save panel without changing it.
func (a *sessionAPI) GetCommitPlan(sourceKey, repoKey string) CommitPlanDTO {
	return a.be().GetCommitPlan(sourceKey, repoKey)
}

// CommitChanges saves the selected files of a clone as one version.
func (a *sessionAPI) CommitChanges(sourceKey, repoKey string, paths []string, message string) CommitResultDTO {
	return a.be().CommitChanges(sourceKey, repoKey, paths, message)
}

// PushBranch publishes a clone's current branch. setUpstream is the user's
// confirmation to publish a branch that has no upstream yet.
func (a *sessionAPI) PushBranch(sourceKey, repoKey string, setUpstream bool) PushResultDTO {
	return a.be().PushBranch(sourceKey, repoKey, setUpstream)
}

// getCommitPlanLocal is the local backend's GetCommitPlan.
func (s *localSession) getCommitPlanLocal(sourceKey, repoKey string) CommitPlanDTO {
	plan := CommitPlanDTO{Files: []git.CommitFile{}}
	path, err := s.resolveRepoPath(sourceKey, repoKey)
	if err != nil {
		plan.Problem = problem(config.ErrNotFound)
		return plan
	}
	ctx, cancel := context.WithTimeout(s.refreshContext(), statusTimeout)
	defer cancel()
	check, err := git.CommitPreflightContext(ctx, path)
	if err != nil {
		plan.Problem = problem(err)
		return plan
	}
	plan.Branch, plan.Blocked, plan.Files = check.Branch, string(check.Blocked), check.Files
	var verified bool
	plan.Account, plan.Name, plan.Email, verified = s.commitIdentity(sourceKey, repoKey)
	if !verified && (plan.Blocked == "" || check.Blocked == git.CodeNothingToCommit) {
		plan.Blocked = string(git.CodeUnverifiedIdentity)
	}
	return plan
}

// commitIdentity is the identity a commit of the clone carries, and whether
// it is verified: the account names one, and the identity proof finds the
// clone's name and email set to it, with no setting or variable that
// overrides them. The origin and the credential rows of the proof matter to
// a push, which the clone's maintenance checks before it runs.
func (s *localSession) commitIdentity(sourceKey, repoKey string) (account, name, email string, verified bool) {
	cfg := s.snapshotRefreshConfig()
	src := cfg.Sources[sourceKey]
	name, email = identity.ResolveIdentity(src.Repos[repoKey], cfg.Accounts[src.Account])
	proof := s.getIdentityProofLocal(sourceKey, repoKey)
	verified = name != "" && email != "" && proof.Reason != "unavailable"
	for _, row := range proof.Settings {
		if row.Key == "user.name" || row.Key == "user.email" {
			verified = verified && len(row.Conflicts) == 0 && row.Source != "unset"
		}
	}
	return src.Account, name, email, verified
}

// commitChangesLocal is the local backend's CommitChanges. It runs under
// the clone gate that fetch and pull take, after the clone's maintenance,
// and reports the clone's new status.
func (s *localSession) commitChangesLocal(sourceKey, repoKey string, paths []string, message string) CommitResultDTO {
	return s.commitChangesRun(s.refreshContext(), sourceKey, repoKey, paths, message)
}

// commitChangesRun is the commit under ctx: a server's request ends it.
func (s *localSession) commitChangesRun(ctx context.Context, sourceKey, repoKey string, paths []string, message string) CommitResultDTO {
	cfg, revision, path, err := s.writableClone(sourceKey, repoKey)
	if err != nil {
		return CommitResultDTO{Problem: problem(err)}
	}
	hash, err := s.underCloneGate(ctx, cfg, sourceKey, repoKey, path, func(ctx context.Context) (string, error) {
		_, name, email, verified := s.commitIdentity(sourceKey, repoKey)
		if !verified {
			// CommitContext refuses an empty identity with unverified_identity.
			name, email = "", ""
		}
		ctx, cancel := context.WithTimeout(ctx, commitTimeout)
		defer cancel()
		return git.CommitContext(ctx, path, git.CommitRequest{Paths: paths, Message: message, Name: name, Email: email})
	})
	if err != nil {
		return CommitResultDTO{Problem: problem(err)}
	}
	s.publishWriteStatus(ctx, cfg, revision, sourceKey, repoKey, path)
	return CommitResultDTO{Hash: hash}
}

// pushBranchLocal is the local backend's PushBranch. The push waits for a
// transfer slot of its server, as a fetch does.
func (s *localSession) pushBranchLocal(sourceKey, repoKey string, setUpstream bool) PushResultDTO {
	return s.pushBranchRun(s.refreshContext(), sourceKey, repoKey, setUpstream)
}

// pushBranchRun is the push under ctx: a server's request ends it.
func (s *localSession) pushBranchRun(ctx context.Context, sourceKey, repoKey string, setUpstream bool) PushResultDTO {
	cfg, revision, path, err := s.writableClone(sourceKey, repoKey)
	if err != nil {
		return PushResultDTO{Problem: problem(err)}
	}
	account := cfg.Accounts[cfg.Sources[sourceKey].Account]
	_, err = s.underCloneGate(ctx, cfg, sourceKey, repoKey, path, func(ctx context.Context) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, fetchTimeout+pushTimeout)
		defer cancel()
		return "", s.onServerCtx(ctx, serverAddr(account), func(ctx context.Context) error {
			release, _, err := s.fetches.acquireFor(ctx, cfg, account)
			if err != nil {
				return err
			}
			defer release()
			return git.PushContext(ctx, path, setUpstream)
		})
	})
	if err != nil {
		return PushResultDTO{Problem: problem(err)}
	}
	s.publishWriteStatus(ctx, cfg, revision, sourceKey, repoKey, path)
	return PushResultDTO{}
}

// writableClone finds a tracked clone a write may change.
func (s *localSession) writableClone(sourceKey, repoKey string) (*config.Config, uint64, string, error) {
	if s.shell.isReadOnly() {
		return nil, 0, "", &remoteError{remoteReadOnly, "the host is read-only: the clone stays as it is"}
	}
	cfg, revision := s.refreshSnapshot()
	entry, ok := cfg.Sources[sourceKey].Repos[repoKey]
	if !ok {
		return nil, 0, "", config.ErrNotFound
	}
	return cfg, revision, status.RepoPath(cfg, sourceKey, repoKey, entry), nil
}

// underCloneGate runs a write under the clone gate, once the clone's
// maintenance leaves no setting that Gitbox does not trust and its
// credential settings in place.
func (s *localSession) underCloneGate(ctx context.Context, cfg *config.Config, sourceKey, repoKey, path string, write func(context.Context) (string, error)) (string, error) {
	report, unlock, err := s.prepareClone(ctx, cfg, repoRef{sourceKey, repoKey}, path, nil, nil)
	if err != nil {
		return "", err
	}
	defer unlock()
	if len(report.Trust) > 0 {
		return "", report.Trust[0].Err()
	}
	if len(report.Warnings) > 0 {
		return "", fmt.Errorf("repository maintenance: %s", strings.Join(report.Warnings, "; "))
	}
	return write(ctx)
}

// publishWriteStatus sends the clone's status after a write, so the list
// and the open page show it at once.
func (s *localSession) publishWriteStatus(ctx context.Context, cfg *config.Config, revision uint64, sourceKey, repoKey, path string) {
	op := s.currentRepoOperation(s.shell.newOperation().atRevision(revision), cfg, sourceKey, repoKey)
	s.publishCompletionStatus(ctx, op, cfg, sourceKey, repoKey, path)
}
