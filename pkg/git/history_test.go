package git

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// historyRepo is an isolated repository whose history fastHistory writes.
func historyRepo(t *testing.T) (string, func(...string) string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "global.gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "0")
	run := func(args ...string) string {
		t.Helper()
		out, err := output(dir, args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(out)
	}
	run("init", "--initial-branch=main")
	run("config", "user.name", "Test Author")
	run("config", "user.email", "test@example.invalid")
	return dir, run
}

// fastHistory writes commits with git fast-import, oldest first, from
// "name:parent,parent" specs, one second apart. It returns each commit's
// hash by name.
func fastHistory(t *testing.T, dir string, specs ...string) map[string]string {
	t.Helper()
	var stream strings.Builder
	marks := map[string]int{}
	for i, spec := range specs {
		name, parents, _ := strings.Cut(spec, ":")
		marks[name] = i + 1
		when := 1_700_000_000 + i
		fmt.Fprintf(&stream, "commit refs/fast-import/scratch\nmark :%d\nauthor Ana García <ana@example.invalid> %d +0000\ncommitter Ana García <ana@example.invalid> %d +0000\ndata %d\n%s\n",
			i+1, when, when, len(name), name)
		for j, p := range strings.Split(parents, ",") {
			switch {
			case p == "":
			case j == 0:
				fmt.Fprintf(&stream, "from :%d\n", marks[p])
			default:
				fmt.Fprintf(&stream, "merge :%d\n", marks[p])
			}
		}
		if parents == "" {
			stream.WriteString("deleteall\n")
		}
		stream.WriteString("\n")
		// Each commit starts from nothing unless it names a parent.
		fmt.Fprintf(&stream, "reset refs/fast-import/scratch\n\n")
	}
	stream.WriteString("done\n")
	res, err := Default.Run(context.Background(), Request{Dir: dir, Args: []string{"fast-import", "--quiet", "--done", "--export-marks=marks"}, Stdin: strings.NewReader(stream.String())})
	if err != nil {
		t.Fatalf("fast-import: %v\n%s", err, res.Stderr)
	}
	data, err := os.ReadFile(filepath.Join(dir, "marks"))
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(dir, "marks"))
	byMark := map[string]string{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		mark, hash, _ := strings.Cut(line, " ")
		byMark[mark] = hash
	}
	hashes := map[string]string{}
	for name, mark := range marks {
		hashes[name] = byMark[fmt.Sprintf(":%d", mark)]
	}
	return hashes
}

// readAll reads every page and returns the pages.
func readAll(t *testing.T, dir string) []HistoryPage {
	t.Helper()
	var pages []HistoryPage
	cursor := ""
	for {
		page, err := ReadHistory(context.Background(), dir, cursor)
		if err != nil {
			t.Fatalf("page %d: %v", len(pages)+1, err)
		}
		pages = append(pages, page)
		if page.Next == "" {
			return pages
		}
		cursor = page.Next
	}
}

func rowsOf(pages []HistoryPage) []GraphRow {
	var rows []GraphRow
	for _, p := range pages {
		rows = append(rows, p.Rows...)
	}
	return rows
}

func commitsOf(rows []GraphRow) []historyCommit {
	commits := make([]historyCommit, len(rows))
	for i, r := range rows {
		commits[i] = historyCommit{Hash: r.Hash, Parents: r.Parents}
	}
	return commits
}

// branchyRepo has merges, an octopus merge, two root commits joined by a
// merge, a feature branch, an upstream one commit behind and one commit
// ahead, and origin/HEAD.
func branchyRepo(t *testing.T) (string, func(...string) string, map[string]string) {
	t.Helper()
	dir, run := historyRepo(t)
	h := fastHistory(t, dir,
		"R1:", "A:R1", "B:A", "F1:A", "F2:F1", "M:B,F2",
		"O1:M", "O2:M", "O3:M", "Oct:M,O1,O2,O3",
		"R2:", "X:R2", "U:Oct", "J:Oct,X", "D:F1")
	run("update-ref", "refs/heads/main", h["J"])
	run("update-ref", "refs/heads/feature", h["F2"])
	run("update-ref", "refs/heads/orphan", h["X"])
	run("remote", "add", "origin", "https://example.invalid/repository.git")
	run("update-ref", "refs/remotes/origin/main", h["U"])
	run("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	run("branch", "--set-upstream-to=origin/main", "main")
	run("update-ref", "-d", "refs/fast-import/scratch")
	return dir, run, h
}

func TestReadHistory_BranchesMergesAndMarks(t *testing.T) {
	dir, run, h := branchyRepo(t)
	pages := readAll(t, dir)
	if len(pages) != 1 {
		t.Fatalf("%d pages for a small history", len(pages))
	}
	page := pages[0]
	rows := page.Rows
	checkLayout(t, nil, commitsOf(rows), rows, nil)

	// Each commit the branches and HEAD reach appears once; D is on no
	// branch and HEAD is on main, so it does not.
	var got []string
	for _, r := range rows {
		got = append(got, r.Hash)
	}
	want := strings.Fields(run("rev-list", "--branches", "--remotes", "HEAD"))
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows %v, want %v", got, want)
	}
	byHash := map[string]GraphRow{}
	for _, r := range rows {
		byHash[r.Hash] = r
	}
	if oct := byHash[h["Oct"]]; !reflect.DeepEqual(oct.Parents, []string{h["M"], h["O1"], h["O2"], h["O3"]}) || oct.Subject != "Oct" || oct.Author != "Ana García" || oct.Time != 1_700_000_009 {
		t.Fatalf("octopus row = %+v", oct)
	}
	for _, root := range []string{"R1", "R2"} {
		if r := byHash[h[root]]; len(r.Parents) != 0 {
			t.Fatalf("root %s has parents %v", root, r.Parents)
		}
	}

	branches := map[string]string{}
	for _, b := range page.Branches {
		if b.Remote != strings.HasPrefix(b.Name, "origin/") {
			t.Errorf("branch %+v: remote flag", b)
		}
		branches[b.Name] = b.Hash
	}
	if want := map[string]string{"main": h["J"], "feature": h["F2"], "orphan": h["X"], "origin/main": h["U"]}; !reflect.DeepEqual(branches, want) {
		t.Fatalf("branches = %v, want %v", branches, want)
	}
	if page.Head != "main" || page.HeadHash != h["J"] || page.Upstream != "origin/main" || page.UpstreamHash != h["U"] {
		t.Fatalf("head %q %s, upstream %q %s", page.Head, page.HeadHash, page.Upstream, page.UpstreamHash)
	}

	marks := func(pick func(GraphRow) bool) []string {
		var names []string
		for name, hash := range h {
			if r, ok := byHash[hash]; ok && pick(r) {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		return names
	}
	if got := marks(func(r GraphRow) bool { return r.Unpublished }); !reflect.DeepEqual(got, []string{"J", "R2", "X"}) {
		t.Errorf("unpublished = %v", got)
	}
	if got := marks(func(r GraphRow) bool { return r.Incoming }); !reflect.DeepEqual(got, []string{"U"}) {
		t.Errorf("incoming = %v", got)
	}
	// origin/HEAD names main: its first-parent line is the main line.
	if got := marks(func(r GraphRow) bool { return r.Main }); !reflect.DeepEqual(got, []string{"A", "B", "J", "M", "Oct", "R1"}) {
		t.Errorf("main line = %v", got)
	}
}

func TestReadHistory_DetachedHead(t *testing.T) {
	dir, run, h := branchyRepo(t)
	run("update-ref", "--no-deref", "HEAD", h["D"])
	page := readAll(t, dir)[0]
	if page.Head != "" || page.HeadHash != h["D"] || page.Upstream != "" {
		t.Fatalf("detached page: head %q %s upstream %q", page.Head, page.HeadHash, page.Upstream)
	}
	found := false
	for _, r := range page.Rows {
		if r.Unpublished || r.Incoming {
			t.Errorf("row %s marked without an upstream", r.Hash)
		}
		found = found || r.Hash == h["D"]
	}
	if !found {
		t.Fatal("the detached HEAD's commit is missing")
	}
	checkLayout(t, nil, commitsOf(page.Rows), page.Rows, nil)
}

func TestReadHistory_NoCommits(t *testing.T) {
	dir, _ := historyRepo(t)
	page, err := ReadHistory(context.Background(), dir, "")
	if err != nil || page.Rows == nil || len(page.Rows) != 0 || page.Next != "" || page.HeadHash != "" {
		t.Fatalf("empty clone: %+v, %v", page, err)
	}
}

// longHistory is a main line of n commits with a side branch merged every
// 37 commits, so lanes stay open across page boundaries.
func longHistory(t *testing.T, n int) (string, func(...string) string, map[string]string) {
	t.Helper()
	dir, run := historyRepo(t)
	specs := []string{"c0:"}
	for i := 1; i < n; i++ {
		prev := fmt.Sprintf("c%d", i-1)
		switch {
		case i%37 == 5:
			specs = append(specs, fmt.Sprintf("s%d:%s", i, prev), fmt.Sprintf("c%d:%s", i, prev))
		case i%37 == 30:
			specs = append(specs, fmt.Sprintf("c%d:%s,s%d", i, prev, i-25))
		default:
			specs = append(specs, fmt.Sprintf("c%d:%s", i, prev))
		}
	}
	h := fastHistory(t, dir, specs...)
	run("update-ref", "refs/heads/main", h[fmt.Sprintf("c%d", n-1)])
	run("update-ref", "-d", "refs/fast-import/scratch")
	return dir, run, h
}

// Older history loads a page at a time; the pages hold each commit once
// and draw what one long page draws.
func TestReadHistory_Pages(t *testing.T) {
	dir, run, _ := longHistory(t, 520)
	pages := readAll(t, dir)
	if len(pages) != 3 || len(pages[0].Rows) != historyPageSize || len(pages[1].Rows) != historyPageSize {
		t.Fatalf("%d pages of %d, %d rows", len(pages), len(pages[0].Rows), len(pages[1].Rows))
	}
	if pages[1].Branches != nil || pages[1].HeadHash != "" {
		t.Fatalf("a later page repeats the refs: %+v", pages[1].Branches)
	}
	rows := rowsOf(pages)
	want := strings.Fields(run("rev-list", "--branches", "HEAD"))
	if len(rows) != len(want) {
		t.Fatalf("%d rows, %d commits", len(rows), len(want))
	}
	commits := commitsOf(rows)
	checkLayout(t, nil, commits, rows, nil)
	one, _ := layoutRows(nil, graphTips{Head: want[0], Main: want[0]}, commits)
	for i := range one {
		one[i].Author, one[i].Time, one[i].Subject = rows[i].Author, rows[i].Time, rows[i].Subject
	}
	if !reflect.DeepEqual(rows, one) {
		t.Fatal("the pages draw a different graph than one page")
	}
}

// A cursor names the same page later: a new commit on a branch, or a
// fetch, does not move the walk it continues.
func TestReadHistory_CursorIsStable(t *testing.T) {
	dir, run, h := longHistory(t, 260)
	first, err := ReadHistory(context.Background(), dir, "")
	if err != nil || first.Next == "" {
		t.Fatalf("first page: %v, next %q", err, first.Next)
	}
	before, err := ReadHistory(context.Background(), dir, first.Next)
	if err != nil {
		t.Fatal(err)
	}
	extra := fastHistory(t, dir, "n1:")
	run("update-ref", "refs/heads/main", extra["n1"])
	run("update-ref", "refs/remotes/origin/elsewhere", h["c3"])
	after, err := ReadHistory(context.Background(), dir, first.Next)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("the same cursor read %d rows, then %d (%v)", len(before.Rows), len(after.Rows), err)
	}
}

// recordingRunner runs git and keeps every request.
type recordingRunner struct{ requests []Request }

func (r *recordingRunner) Run(ctx context.Context, req Request) (Result, error) {
	r.requests = append(r.requests, req)
	return execRunner{}.Run(ctx, req)
}

// snapshot hashes every file under dir, .git included.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		sum := sha256.Sum256(data)
		files[rel] = base64.StdEncoding.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// Reading the graph of a partial clone fetches nothing and writes nothing:
// every file of the clone, its index, refs, objects and working tree, is
// byte-identical before and after, and every git command ran with lazy
// fetches off and without optional locks.
func TestReadHistory_PartialCloneUntouched(t *testing.T) {
	for _, filter := range []string{"blob:none", "tree:0"} {
		t.Run(filter, func(t *testing.T) {
			src, run := historyRepo(t)
			for i := range 230 {
				writeFile(t, filepath.Join(src, fmt.Sprintf("f%d.txt", i%7)), fmt.Sprintf("version %d\n", i))
				run("add", ".")
				run("commit", "-q", "-m", fmt.Sprintf("change %d", i))
			}
			run("config", "uploadpack.allowFilter", "true")
			dst := filepath.Join(t.TempDir(), "partial")
			if _, err := output("", "clone", "-q", "--filter="+filter, "file://"+filepath.ToSlash(src), dst); err != nil {
				t.Fatal(err)
			}
			if promisor, _ := output(dst, "config", "remote.origin.promisor"); strings.TrimSpace(promisor) != "true" {
				t.Fatal("the clone is not partial")
			}
			// Uncommitted work, staged and unstaged, and a new file.
			writeFile(t, filepath.Join(dst, "f1.txt"), "edited\n")
			writeFile(t, filepath.Join(dst, "f2.txt"), "staged\n")
			if _, err := output(dst, "add", "f2.txt"); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(dst, "new.txt"), "untracked\n")
			// The source goes away: a fetch could only fail.
			if err := os.RemoveAll(src); err != nil {
				t.Fatal(err)
			}

			before := snapshot(t, dst)
			recorder := &recordingRunner{}
			SetRunnerForTest(t, recorder)
			pages := readAll(t, dst)
			after := snapshot(t, dst)
			if !maps.Equal(before, after) {
				t.Fatalf("reading the history changed the clone:\nbefore %v\nafter  %v", before, after)
			}
			if rows := rowsOf(pages); len(rows) != 230 || len(pages) != 2 {
				t.Fatalf("%d rows in %d pages", len(rows), len(pages))
			}
			for _, req := range recorder.requests {
				if req.Env != localObjectsOnly || req.Args[0] != "--no-optional-locks" {
					t.Errorf("git %v ran with env %v", req.Args, req.Env)
				}
				if env := strings.Join(req.environ(), "\n"); !strings.Contains(env, "GIT_NO_LAZY_FETCH=1") {
					t.Errorf("git %v may fetch missing objects", req.Args)
				}
			}
		})
	}
}

// A cursor comes back from the window, so the reader refuses one it did
// not write before it runs git.
func TestReadHistory_RefusesForeignCursors(t *testing.T) {
	dir, _, h := branchyRepo(t)
	encode := func(raw string) string { return base64.RawURLEncoding.EncodeToString([]byte(raw)) }
	valid := encodeHistoryCursor(historyCursor{Version: historyCursorVersion, Tips: []string{h["J"]}, Skip: 1})
	if _, err := decodeHistoryCursor(valid); err != nil {
		t.Fatalf("own cursor refused: %v", err)
	}
	for name, cursor := range map[string]string{
		"not base64":      "%%%",
		"not json":        encode("tips"),
		"other version":   encode(`{"v":2,"t":["` + h["J"] + `"],"s":0}`),
		"option as a tip": encode(`{"v":1,"t":["--output=/tmp/x"],"s":0}`),
		"short tip":       encode(`{"v":1,"t":["abc"],"s":0}`),
		"no tips":         encode(`{"v":1,"t":[],"s":0}`),
		"negative skip":   encode(`{"v":1,"t":["` + h["J"] + `"],"s":-5}`),
		"bad lane":        encode(`{"v":1,"t":["` + h["J"] + `"],"s":0,"l":[{"h":"HEAD"}]}`),
		"repeated lane":   encode(`{"v":1,"t":["` + h["J"] + `"],"s":0,"l":[{"h":"` + h["A"] + `"},{"h":"` + h["A"] + `"}]}`),
		"unknown flag":    encode(`{"v":1,"t":["` + h["J"] + `"],"s":0,"l":[{"h":"` + h["A"] + `","f":64}]}`),
		"bad mark":        encode(`{"v":1,"t":["` + h["J"] + `"],"s":0,"k":{"h":"-n"}}`),
	} {
		recorder := &recordingRunner{}
		SetRunnerForTest(t, recorder)
		_, err := ReadHistory(context.Background(), dir, cursor)
		gitErr, ok := errors.AsType[*GitError](err)
		if !ok || !errors.Is(err, errBadCursor) || strings.Contains(gitErr.Error(), cursor) {
			t.Errorf("%s: err = %v", name, err)
		}
		if len(recorder.requests) != 0 {
			t.Errorf("%s: git ran %d times", name, len(recorder.requests))
		}
	}
}

func TestParseHistoryLog(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	long := strings.Repeat("é", 400)
	got, err := parseHistoryLog(a + "\x00" + b + "\x00Ana\x001700000000\x00" + long + "\x00" + b + "\x00\x00Bo\x001\x00x | y\x00")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !reflect.DeepEqual(got[0].Parents, []string{b}) || len(got[1].Parents) != 0 || got[1].Subject != "x | y" {
		t.Fatalf("parsed %+v", got)
	}
	if s := got[0].Subject; len(s) > maxSubject || !strings.HasPrefix(long, s) || !utf8.ValidString(s) {
		t.Fatalf("long subject clipped to %d bytes, valid %v", len(s), utf8.ValidString(s))
	}
	for _, bad := range []string{a + "\x00", a + "\x00\x00Ana\x00when\x00s\x00", "zz\x00\x00Ana\x001\x00s\x00", a + "\x00--all\x00Ana\x001\x00s\x00"} {
		if _, err := parseHistoryLog(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
