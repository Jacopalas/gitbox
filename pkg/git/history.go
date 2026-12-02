package git

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The history reader (#548) returns a clone's history one page at a time,
// laid out by layoutRows. It keeps nothing between calls: the cursor of a
// page holds the commits the walk started from, how many commits the pages
// before it covered and the lanes they left open. Given the same cursor it
// answers the same page, and a fetch between two pages does not change the
// walk. Every git command runs with localObjectsOnly and
// --no-optional-locks, so a partial clone fetches nothing and the clone is
// never written.
//
// Ordering. git log in its default order streams commits newest first by
// commit date and stops after one page; --date-order and --topo-order must
// read every commit before printing the first one unless the clone has a
// commit-graph file. Measured on a blobless clone of git/git (86,479
// commits, 10 branch tips; Apple silicon, warm cache, median of 7 runs),
// 200 commits per page:
//
//	                   no commit-graph           with commit-graph
//	                   page 1  page 20  page 100  page 1  page 20  page 100
//	default order       12 ms   29 ms    99 ms     12 ms   12 ms    15 ms
//	--date-order       378 ms  378 ms   380 ms     12 ms   17 ms    27 ms
//	--topo-order       442 ms  415 ms   413 ms     12 ms   34 ms    35 ms
//
// Without a commit-graph both sorted orders cost a full walk (a plain
// rev-list --count of the same tips takes 405 ms) on every page; the
// default order costs the commits it prints plus the ones --skip passes
// over, about 1 ms per thousand. A fresh clone has no commit-graph file, so
// the reader uses the default order and resumes with --skip. Resuming from
// the open lanes instead would avoid the skipped commits, but with skewed
// dates it can print a commit a second time; --skip over the same tips
// cannot. Skewed dates can put a parent before its child, which layoutRows
// accepts. ReadHistory itself, with the for-each-ref and rev-parse of the
// first page, took 22 ms for page 1 and 28 ms for page 20 on that clone
// without a commit-graph.

// historyPageSize is how many commits one page holds.
const historyPageSize = 200

// maxSubject bounds the subject of a row, in bytes.
const maxSubject = 512

// Cursor bounds, far above any real clone; a cursor past them is refused.
const (
	maxCursorTips  = 100_000
	maxCursorLanes = 100_000
)

// HistoryBranch is a local or remote-tracking branch the graph labels.
type HistoryBranch struct {
	// Name is the short name: "main", or "origin/main" for a remote one.
	Name   string `json:"name"`
	Remote bool   `json:"remote"`
	Hash   string `json:"hash"`
}

// HistoryPage is one page of a clone's history. Branches, Head and
// Upstream describe the clone when the first page was read; later pages
// leave them empty, since their walk continues from that moment.
type HistoryPage struct {
	Rows     []GraphRow      `json:"rows"`
	Branches []HistoryBranch `json:"branches,omitempty"`
	// Head is the checked-out branch; empty when HEAD is detached or the
	// clone has no commit. HeadHash is the commit HEAD names.
	Head     string `json:"head,omitempty"`
	HeadHash string `json:"headHash,omitempty"`
	// Upstream is the short name of HEAD's upstream, such as "origin/main";
	// empty without one. UpstreamHash is its commit.
	Upstream     string `json:"upstream,omitempty"`
	UpstreamHash string `json:"upstreamHash,omitempty"`
	// Next is the cursor of the following page; empty at the end.
	Next string `json:"next,omitempty"`
}

// historyCursor is what a page hands to the next one.
type historyCursor struct {
	Version int       `json:"v"`
	Tips    []string  `json:"t"`
	Skip    int       `json:"s"`
	Lanes   []lane    `json:"l,omitempty"`
	Marks   graphTips `json:"k"`
}

const historyCursorVersion = 1

// errBadCursor is the cause of the error for a cursor this reader did not
// write.
var errBadCursor = errors.New("invalid history cursor")

// ReadHistory returns the page of history the cursor names; an empty
// cursor names the first page.
func ReadHistory(ctx context.Context, repoPath, cursor string) (HistoryPage, error) {
	var page HistoryPage
	var cur historyCursor
	if cursor == "" {
		var err error
		if page, cur, err = readHistoryStart(ctx, repoPath); err != nil {
			return HistoryPage{}, err
		}
		if len(cur.Tips) == 0 {
			page.Rows = []GraphRow{}
			return page, nil // a clone without commits
		}
	} else {
		var err error
		if cur, err = decodeHistoryCursor(cursor); err != nil {
			e := newGitErrorContext(ctx, "log", err, nil)
			e.Detail = "invalid cursor"
			return HistoryPage{}, e
		}
	}

	out, err := outputRequest(ctx, Request{
		Dir: repoPath,
		Args: []string{"--no-optional-locks", "log", "--no-color", "--no-decorate", "--no-show-signature",
			"--encoding=UTF-8", "-z", "--format=%H%x00%P%x00%an%x00%at%x00%s",
			"--skip=" + strconv.Itoa(cur.Skip), "--max-count=" + strconv.Itoa(historyPageSize+1), "--stdin"},
		Env:   localObjectsOnly,
		Stdin: strings.NewReader(strings.Join(cur.Tips, "\n") + "\n"),
	})
	if err != nil {
		return HistoryPage{}, err
	}
	commits, err := parseHistoryLog(out)
	if err != nil {
		e := newGitErrorContext(ctx, "log", err, nil)
		e.Detail = "malformed output"
		return HistoryPage{}, e
	}
	more := len(commits) > historyPageSize
	if more {
		commits = commits[:historyPageSize]
	}
	rows, lanes := layoutRows(cur.Lanes, cur.Marks, commits)
	page.Rows = rows
	if more {
		cur.Skip += historyPageSize
		cur.Lanes = lanes
		page.Next = encodeHistoryCursor(cur)
	}
	return page, nil
}

// historyRefsFormat prints one record per branch, its fields separated by
// NUL: the current-branch marker, the ref, its object, the object's type,
// the symref target and the upstream ref.
const historyRefsFormat = "--format=%(HEAD)%00%(refname)%00%(objectname)%00%(objecttype)%00%(symref)%00%(upstream)"

// readHistoryStart reads the branches and HEAD, and returns the cursor of
// the first page. A clone without commits has no tips.
func readHistoryStart(ctx context.Context, repoPath string) (HistoryPage, historyCursor, error) {
	out, err := localObjectOutput(ctx, repoPath, "--no-optional-locks", "for-each-ref", historyRefsFormat, "refs/heads/", "refs/remotes/")
	if err != nil {
		return HistoryPage{}, historyCursor{}, err
	}
	refs, err := parseHistoryRefs(out)
	if err != nil {
		e := newGitErrorContext(ctx, "for-each-ref", err, nil)
		e.Detail = "malformed output"
		return HistoryPage{}, historyCursor{}, e
	}
	headHash, err := headCommit(ctx, repoPath)
	if err != nil {
		return HistoryPage{}, historyCursor{}, err
	}
	page, marks, tips := refs.describe(headHash)
	page.Branches = refs.branches
	if headHash != "" {
		tips = append(tips, headHash)
	}
	slices.Sort(tips)
	return page, historyCursor{Version: historyCursorVersion, Tips: slices.Compact(tips), Marks: marks}, nil
}

// headCommit returns the commit HEAD names, or "" when its branch has no
// commit yet.
func headCommit(ctx context.Context, repoPath string) (string, error) {
	args := []string{"--no-optional-locks", "rev-parse", "--verify", "--quiet", "HEAD^{commit}"}
	res, err := Default.Run(ctx, Request{Dir: repoPath, Args: args, Env: localObjectsOnly})
	if err != nil {
		if res.ExitCode == 1 && len(res.Stdout) == 0 && ctx.Err() == nil {
			return "", nil // an unborn branch: --verify --quiet says no more
		}
		return "", failure(ctx, "rev-parse", err, res, res.Stderr)
	}
	hash := strings.TrimSpace(string(res.Stdout))
	if !isObjectID(hash) {
		e := newGitErrorContext(ctx, "rev-parse", errors.New("unexpected output"), nil)
		e.Detail = "malformed output"
		return "", e
	}
	return hash, nil
}

// historyRefs are the branches of a clone as for-each-ref reported them.
type historyRefs struct {
	branches []HistoryBranch
	// hashes maps each full ref name to its commit.
	hashes map[string]string
	// current is the checked-out branch's full ref and its upstream's.
	current, upstream string
	// originHead is the branch origin/HEAD points to, as a full ref.
	originHead string
}

func parseHistoryRefs(out string) (historyRefs, error) {
	refs := historyRefs{hashes: map[string]string{}}
	for line := range strings.SplitSeq(out, "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\x00")
		if len(fields) != 6 {
			return historyRefs{}, errMalformedRefs
		}
		marker, ref, hash, kind, symref, upstream := fields[0], fields[1], fields[2], fields[3], fields[4], fields[5]
		if (marker != "*" && marker != " ") || !isObjectID(hash) || !validRefName(ref) {
			return historyRefs{}, errMalformedRefs
		}
		if ref == "refs/remotes/origin/HEAD" && symref != "" {
			refs.originHead = symref
		}
		if marker == "*" {
			if refs.current != "" {
				return historyRefs{}, errMalformedRefs
			}
			refs.current, refs.upstream = ref, upstream
		}
		// A symbolic ref (origin/HEAD) repeats a branch; a ref to a tag or
		// a tree has no history to draw.
		if symref != "" || kind != "commit" {
			continue
		}
		name, remote := strings.CutPrefix(ref, "refs/remotes/")
		if !remote {
			name = strings.TrimPrefix(ref, "refs/heads/")
		}
		refs.hashes[ref] = hash
		refs.branches = append(refs.branches, HistoryBranch{Name: name, Remote: remote, Hash: hash})
	}
	return refs, nil
}

// describe fills the page's HEAD and upstream, and returns the commits the
// layout marks and the tips the walk starts from.
func (r historyRefs) describe(headHash string) (HistoryPage, graphTips, []string) {
	var page HistoryPage
	page.HeadHash = headHash
	page.Head = strings.TrimPrefix(r.current, "refs/heads/")
	if upstreamHash, ok := r.hashes[r.upstream]; ok && r.current != "" {
		page.Upstream = shortBranch(r.upstream)
		page.UpstreamHash = upstreamHash
	}
	marks := graphTips{Head: headHash, Upstream: page.UpstreamHash, Main: r.mainTip()}
	tips := make([]string, 0, len(r.branches)+1)
	for _, b := range r.branches {
		tips = append(tips, b.Hash)
	}
	return page, marks, tips
}

// mainTip is the commit of the default branch: origin/HEAD's branch, or
// main, or master; the local branch when it exists, else origin's.
func (r historyRefs) mainTip() string {
	var names []string
	if branch, ok := strings.CutPrefix(r.originHead, "refs/remotes/origin/"); ok {
		names = append(names, branch)
	}
	names = append(names, "main", "master")
	for _, name := range names {
		for _, ref := range []string{"refs/heads/" + name, "refs/remotes/origin/" + name} {
			if hash, ok := r.hashes[ref]; ok {
				return hash
			}
		}
	}
	return ""
}

func shortBranch(ref string) string {
	if name, ok := strings.CutPrefix(ref, "refs/remotes/"); ok {
		return name
	}
	return strings.TrimPrefix(ref, "refs/heads/")
}

// parseHistoryLog reads the -z log output of the reader's format: five
// fields per commit, each ended by NUL.
func parseHistoryLog(out string) ([]historyCommit, error) {
	if out == "" {
		return nil, nil
	}
	if !strings.HasSuffix(out, "\x00") {
		return nil, errors.New("incomplete commit record")
	}
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if len(fields)%5 != 0 {
		return nil, errors.New("invalid commit record")
	}
	commits := make([]historyCommit, 0, len(fields)/5)
	for i := 0; i < len(fields); i += 5 {
		hash, parents := fields[i], strings.Fields(fields[i+1])
		when, err := strconv.ParseInt(fields[i+3], 10, 64)
		if !isObjectID(hash) || err != nil || slices.ContainsFunc(parents, func(p string) bool { return !isObjectID(p) }) {
			return nil, errors.New("invalid commit record")
		}
		commits = append(commits, historyCommit{
			Hash: hash, Parents: parents, Author: fields[i+2], Time: when, Subject: clip(fields[i+4], maxSubject),
		})
	}
	return commits, nil
}

// clip cuts s to at most n bytes, at a rune boundary.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func encodeHistoryCursor(c historyCursor) string {
	data, _ := json.Marshal(c) // plain strings and numbers: it cannot fail
	return base64.RawURLEncoding.EncodeToString(data)
}

// decodeHistoryCursor parses a cursor from the window. It reaches git as
// revisions and a --skip count, so everything in it is checked here.
func decodeHistoryCursor(s string) (historyCursor, error) {
	data, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return historyCursor{}, errBadCursor
	}
	var c historyCursor
	if json.Unmarshal(data, &c) != nil || c.Version != historyCursorVersion || c.Skip < 0 ||
		len(c.Tips) == 0 || len(c.Tips) > maxCursorTips || len(c.Lanes) > maxCursorLanes {
		return historyCursor{}, errBadCursor
	}
	for _, tip := range c.Tips {
		if !isObjectID(tip) {
			return historyCursor{}, errBadCursor
		}
	}
	awaited := make(map[string]bool, len(c.Lanes))
	for _, l := range c.Lanes {
		if !isObjectID(l.Hash) || awaited[l.Hash] || l.Flags&^allLaneFlags != 0 {
			return historyCursor{}, errBadCursor
		}
		awaited[l.Hash] = true
	}
	for _, mark := range []string{c.Marks.Head, c.Marks.Upstream, c.Marks.Main} {
		if mark != "" && !isObjectID(mark) {
			return historyCursor{}, errBadCursor
		}
	}
	return c, nil
}
