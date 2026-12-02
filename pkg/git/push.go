package git

import (
	"context"
	"strings"
)

// upstreamRef is where a branch publishes: its upstream's remote and the
// branch's name there, and how the two compare after the last fetch.
type upstreamRef struct {
	remote, ref string
	// track is Git's comparison without brackets: "", "gone", "ahead 2",
	// "behind 1" or "ahead 2, behind 1".
	track string
}

// PushContext publishes the current branch on the happy path only (#550).
// It fetches the upstream first and pushes only when the branch is ahead of
// it and not behind. A branch with no upstream is refused with
// CodeNoUpstream unless setUpstream says the user agreed to publish it to
// origin under its own name; the push then records origin as its upstream.
// It never forces, never skips hooks and never prompts.
func PushContext(ctx context.Context, repoPath string, setUpstream bool) error {
	st, err := PullStatusContext(ctx, repoPath)
	if err != nil {
		return err
	}
	if st.Branch == "" {
		return newGitErrorContext(ctx, "status", errMalformedStatus, nil)
	}
	if st.Branch == "(detached)" {
		return refused("push", CodeDetached)
	}
	local := "refs/heads/" + st.Branch
	up, err := branchUpstream(ctx, repoPath, local)
	if err != nil {
		return err
	}
	fresh := up.remote != "" && up.remote != "."
	if !fresh {
		if !setUpstream {
			return refused("push", CodeNoUpstream)
		}
		up = upstreamRef{remote: "origin", ref: local}
	}

	if _, err := FetchCapturedContext(ctx, repoPath, up.remote); err != nil {
		return err
	}
	if fresh {
		if up, err = branchUpstream(ctx, repoPath, local); err != nil {
			return err
		}
		ahead, behind := strings.Contains(up.track, "ahead"), strings.Contains(up.track, "behind")
		switch {
		case up.track == "gone":
			return refused("push", CodeUpstreamGone)
		case ahead && behind:
			return refused("push", CodeDiverged)
		case behind:
			return refused("push", CodeBehind)
		case !ahead:
			return refused("push", CodeNothingToPush)
		}
	}

	args := []string{"push"}
	if !fresh {
		args = append(args, "--set-upstream")
	}
	args = append(args, "--", up.remote, local+":"+up.ref)
	res, err := Default.Run(ctx, Request{Dir: repoPath, Args: args, extraEnv: sshReuseEnv(ctx, repoPath)})
	if err != nil {
		e := failure(ctx, "push", err, res, res.combined())
		if ctx.Err() == nil {
			if code := pushCode(strings.ToLower(e.stderr)); code != "" {
				e.reclassify(code)
			}
		}
		return e
	}
	return nil
}

// branchUpstream reads where the branch named by ref publishes. The pattern
// of for-each-ref is a glob, so only the line of that exact ref counts.
func branchUpstream(ctx context.Context, repoPath, ref string) (upstreamRef, error) {
	out, err := outputContext(ctx, repoPath, "for-each-ref",
		"--format=%(refname)%00%(upstream:remotename)%00%(upstream:remoteref)%00%(upstream:track,nobracket)", ref)
	if err != nil {
		return upstreamRef{}, err
	}
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Split(line, "\x00")
		if len(fields) == 4 && fields[0] == ref {
			return upstreamRef{remote: fields[1], ref: fields[2], track: fields[3]}, nil
		}
	}
	return upstreamRef{}, nil
}

// pushCode reads what the server answered a refused push, in lower case.
// The fetch just before it signed in with the same credential, so a 403
// here means the credential may read and not write.
func pushCode(lower string) GitCode {
	has := func(fragments ...string) bool {
		for _, f := range fragments {
			if strings.Contains(lower, f) {
				return true
			}
		}
		return false
	}
	switch {
	// GitHub (GH006), GitLab, Gitea and Forgejo name the protected
	// branch; Bitbucket refuses the update of the branch.
	case has("protected branch", "gh006", "permission denied to update branch"):
		return CodeProtectedBranch
	case strings.Contains(lower, "permission to ") && strings.Contains(lower, " denied to "),
		has("write access to repository not granted", "marked as read only", "not allowed to push code",
			"permission denied for writing", "error: 403", "http 403"):
		return CodePushDenied
	case has("hook declined"):
		return CodeHookRejected
	case has("non-fast-forward", "fetch first", "updates were rejected"):
		return CodeNotFastForward
	}
	return ""
}
