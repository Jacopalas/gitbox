package git

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// graph builds commits, newest first, from "hash:parent,parent" specs.
func graph(specs ...string) []historyCommit {
	commits := make([]historyCommit, 0, len(specs))
	for _, s := range specs {
		hash, parents, _ := strings.Cut(s, ":")
		c := historyCommit{Hash: hash, Subject: "subject " + hash}
		if parents != "" {
			c.Parents = strings.Split(parents, ",")
		}
		commits = append(commits, c)
	}
	return commits
}

// checkLayout checks what any layout must hold, from the rows alone:
//   - each commit has one row, in order;
//   - the lanes below a row are the lanes above the next one, each lane
//     above a row ends at the commit or crosses the row, and the lanes
//     below a row are exactly the distinct commits still awaited;
//   - every line that leaves a commit towards a parent reaches that parent
//     when the parent comes later in the input, and every parent that comes
//     later is reached; a parent outside the input stays awaited at the end.
//
// It returns the parent edges it followed, as "child>parent".
func checkLayout(t *testing.T, open []lane, commits []historyCommit, rows []GraphRow, after []lane) []string {
	t.Helper()
	if len(rows) != len(commits) {
		t.Fatalf("%d rows for %d commits", len(rows), len(commits))
	}
	position := map[string]int{}
	for i, c := range commits {
		position[c.Hash] = i
	}
	// waits[slot] are the children whose line runs in that slot; awaited is
	// the parent each slot leads to.
	waits := make([][]string, len(open))
	awaited := make([]string, len(open))
	for i, l := range open {
		awaited[i] = l.Hash
	}
	var followed []string
	for r, row := range rows {
		c := commits[r]
		if row.Hash != c.Hash {
			t.Fatalf("row %d is %s, want %s", r, row.Hash, c.Hash)
		}
		top := make([]bool, len(waits))
		nextWaits := map[int][]string{}
		nextAwaited := map[int]string{}
		for _, e := range row.Edges {
			if e.Kind == EdgeIn || e.Kind == EdgePass {
				if e.From < 0 || e.From >= len(waits) || top[e.From] {
					t.Fatalf("row %d: edge %+v starts at a lane that is not open or is used twice", r, e)
				}
				top[e.From] = true
			}
			switch e.Kind {
			case EdgeIn:
				if e.To != row.Lane || e.From != row.Lane {
					t.Fatalf("row %d: in edge %+v does not end at the node in lane %d", r, e, row.Lane)
				}
				if awaited[e.From] != c.Hash {
					t.Fatalf("row %d: lane %d awaits %s, not %s", r, e.From, awaited[e.From], c.Hash)
				}
				for _, child := range waits[e.From] {
					followed = append(followed, child+">"+c.Hash)
				}
			case EdgePass:
				nextWaits[e.To] = append(nextWaits[e.To], waits[e.From]...)
				setAwaited(t, r, nextAwaited, e.To, awaited[e.From])
			case EdgeOut:
				if e.From != row.Lane {
					t.Fatalf("row %d: out edge %+v does not leave the node in lane %d", r, e, row.Lane)
				}
				nextWaits[e.To] = append(nextWaits[e.To], c.Hash)
			default:
				t.Fatalf("row %d: edge kind %q", r, e.Kind)
			}
		}
		for slot, used := range top {
			if !used {
				t.Fatalf("row %d: open lane %d is neither crossed nor ended", r, slot)
			}
		}
		// The out edges name no parent; the parent of each is the one its
		// slot awaits, which a pass edge or the parent list settles.
		for slot, children := range nextWaits {
			if _, ok := nextAwaited[slot]; ok {
				continue
			}
			if !slices.Contains(children, c.Hash) {
				t.Fatalf("row %d: slot %d has no line", r, slot)
			}
			nextAwaited[slot] = "?" + c.Hash
		}
		width := len(nextWaits)
		waits, awaited = make([][]string, width), make([]string, width)
		for slot := range width {
			if _, ok := nextWaits[slot]; !ok {
				t.Fatalf("row %d: lanes below are not contiguous: %v", r, nextWaits)
			}
			waits[slot], awaited[slot] = nextWaits[slot], nextAwaited[slot]
		}
		resolveNewLanes(t, r, c, awaited, rows[r+1:], commits[r+1:])
	}
	if len(after) != len(awaited) {
		t.Fatalf("%d lanes open after the page, %d drawn", len(after), len(awaited))
	}
	seenAfter := map[string]bool{}
	for i, l := range after {
		if l.Hash == "" || seenAfter[l.Hash] {
			t.Fatalf("open lanes %v hold an empty or repeated commit", after)
		}
		seenAfter[l.Hash] = true
		if !strings.HasPrefix(awaited[i], "?") && awaited[i] != l.Hash {
			t.Fatalf("lane %d awaits %s, drawn as %s", i, l.Hash, awaited[i])
		}
		for _, child := range waits[i] {
			if pos, ok := position[child]; ok && !slices.Contains(commits[pos].Parents, l.Hash) {
				t.Fatalf("open lane %d leads %s to %s, not a parent", i, child, l.Hash)
			}
		}
	}
	// Every parent that comes later is reached, and only parents are.
	for _, edge := range followed {
		child, parent, _ := strings.Cut(edge, ">")
		if !slices.Contains(commits[position[child]].Parents, parent) {
			t.Fatalf("line from %s reaches %s, not a parent", child, parent)
		}
	}
	for i, c := range commits {
		for _, p := range c.Parents {
			if pos, ok := position[p]; ok && pos > i && !slices.Contains(followed, c.Hash+">"+p) {
				t.Fatalf("parent edge %s>%s is missing", c.Hash, p)
			}
		}
	}
	return followed
}

func setAwaited(t *testing.T, r int, awaited map[int]string, slot int, hash string) {
	t.Helper()
	if prev, ok := awaited[slot]; ok && prev != hash {
		t.Fatalf("row %d: lane %d awaits both %s and %s", r, slot, prev, hash)
	}
	awaited[slot] = hash
}

// resolveNewLanes names the commit a lane opened in row r awaits: the
// commit whose in edge it reaches first, which must be a parent of c. A lane
// that reaches no in edge awaits a parent outside the rows.
func resolveNewLanes(t *testing.T, r int, c historyCommit, awaited []string, rest []GraphRow, later []historyCommit) {
	t.Helper()
	for slot, a := range awaited {
		if !strings.HasPrefix(a, "?") {
			continue
		}
		at := slot
		awaited[slot] = "?"
	follow:
		for k, row := range rest {
			for _, e := range row.Edges {
				switch {
				case e.Kind == EdgeIn && e.From == at:
					if !slices.Contains(c.Parents, later[k].Hash) {
						t.Fatalf("row %d: new lane %d reaches %s, not a parent of %s", r, slot, later[k].Hash, c.Hash)
					}
					awaited[slot] = later[k].Hash
					break follow
				case e.Kind == EdgePass && e.From == at:
					at = e.To
					continue follow
				}
			}
			t.Fatalf("row %d: lane %d disappears", r, at)
		}
	}
}

func TestLayoutRows_MergeGolden(t *testing.T) {
	commits := graph("M:A,B", "A:C", "B:C", "C:")
	rows, after := layoutRows(nil, graphTips{}, commits)
	want := [][]GraphEdge{
		{{From: 0, To: 0, Kind: EdgeOut}, {From: 0, To: 1, Kind: EdgeOut}},
		{{From: 0, To: 0, Kind: EdgeIn}, {From: 1, To: 1, Kind: EdgePass}, {From: 0, To: 0, Kind: EdgeOut}},
		{{From: 1, To: 1, Kind: EdgeIn}, {From: 0, To: 0, Kind: EdgePass}, {From: 1, To: 0, Kind: EdgeOut}},
		{{From: 0, To: 0, Kind: EdgeIn}},
	}
	lanes := []int{0, 0, 1, 0}
	for i, row := range rows {
		if row.Lane != lanes[i] || !reflect.DeepEqual(row.Edges, want[i]) {
			t.Errorf("row %s: lane %d edges %+v, want lane %d edges %+v", row.Hash, row.Lane, row.Edges, lanes[i], want[i])
		}
	}
	if len(after) != 0 {
		t.Errorf("lanes left open: %v", after)
	}
	checkLayout(t, nil, commits, rows, after)
}

func TestLayoutRows_Shapes(t *testing.T) {
	cases := []struct {
		name    string
		commits []historyCommit
		// width is the most lanes any row draws.
		width int
	}{
		{"linear", graph("C:B", "B:A", "A:"), 1},
		{"branch and merge", graph("M:F,E", "F:D", "E:D", "D:C", "C:"), 2},
		{"octopus merge", graph("O:A,B,C,D", "A:R", "B:R", "C:R", "D:R", "R:"), 4},
		{"several root commits", graph("M:A,X", "A:", "X:Y", "Y:"), 2},
		{"two unrelated tips", graph("T1:A", "T2:X", "A:", "X:"), 2},
		{"merge of a merge", graph("M2:M1,G", "M1:A,F", "G:F", "F:A", "A:"), 3},
		{"branch tip below its fork", graph("T:B", "B:A", "S:A", "A:"), 2},
		{"duplicate and self parents", graph("D:A,A,D", "A:"), 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows, after := layoutRows(nil, graphTips{}, tc.commits)
			checkLayout(t, nil, tc.commits, rows, after)
			if len(after) != 0 {
				t.Errorf("lanes left open after the whole history: %v", after)
			}
			if got := maxWidth(rows); got != tc.width {
				t.Errorf("width = %d, want %d", got, tc.width)
			}
		})
	}
}

func maxWidth(rows []GraphRow) int {
	width := 0
	for _, row := range rows {
		width = max(width, row.Lane+1)
		for _, e := range row.Edges {
			width = max(width, e.From+1, e.To+1)
		}
	}
	return width
}

// A page continues the lanes of the page before it: splitting the history
// anywhere draws the same rows.
func TestLayoutRows_PagesContinue(t *testing.T) {
	commits := graph("O:A,B,C", "M:A,X", "A:F", "B:F", "C:F", "X:Y", "F:R", "Y:", "R:")
	whole, _ := layoutRows(nil, graphTips{}, commits)
	for split := range len(commits) + 1 {
		first, open := layoutRows(nil, graphTips{}, commits[:split])
		second, after := layoutRows(open, graphTips{}, commits[split:])
		if got := append(first, second...); !reflect.DeepEqual(got, whole) {
			t.Fatalf("split at %d draws %+v, want %+v", split, got, whole)
		}
		checkLayout(t, open, commits[split:], second, after)
	}
}

func TestLayoutRows_Marks(t *testing.T) {
	// main: R-A-B, pushed to origin/main at A; HEAD at B (one unpublished
	// commit); origin/main also has U (one incoming commit) after A.
	commits := graph("U:A", "B:A", "A:R", "R:")
	tips := graphTips{Head: "B", Upstream: "U", Main: "B"}
	rows, after := layoutRows(nil, tips, commits)
	checkLayout(t, nil, commits, rows, after)
	marks := map[string]string{}
	for _, row := range rows {
		marks[row.Hash] = fmt.Sprintf("main=%v unpublished=%v incoming=%v", row.Main, row.Unpublished, row.Incoming)
	}
	want := map[string]string{
		"U": "main=false unpublished=false incoming=true",
		"B": "main=true unpublished=true incoming=false",
		"A": "main=true unpublished=false incoming=false",
		"R": "main=true unpublished=false incoming=false",
	}
	if !reflect.DeepEqual(marks, want) {
		t.Fatalf("marks = %v, want %v", marks, want)
	}
	// The incoming commit's line is dashed down to the shared commit.
	for _, e := range rows[0].Edges {
		if !e.Incoming {
			t.Errorf("edge of the incoming commit %+v is not marked incoming", e)
		}
	}
	// Without an upstream nothing is unpublished or incoming.
	rows, _ = layoutRows(nil, graphTips{Head: "B", Main: "B"}, commits)
	for _, row := range rows {
		if row.Unpublished || row.Incoming {
			t.Errorf("row %s is marked without an upstream", row.Hash)
		}
	}
}

// A detached HEAD is a tip like any other: what it reaches is HEAD's, and a
// second parent leaves the main line.
func TestLayoutRows_DetachedHeadAndMainFirstParent(t *testing.T) {
	commits := graph("M:A,F", "D:F", "F:A", "A:")
	rows, after := layoutRows(nil, graphTips{Head: "D", Main: "M"}, commits)
	checkLayout(t, nil, commits, rows, after)
	main := map[string]bool{}
	for _, row := range rows {
		main[row.Hash] = row.Main
	}
	if !main["M"] || main["D"] || main["F"] || !main["A"] {
		t.Fatalf("main line = %v, want M and A only", main)
	}
}

// Skewed dates put a parent before its child. Inside a page the child's
// edge is dropped; the layout still holds and no lane leaks.
func TestLayoutRows_ParentBeforeChild(t *testing.T) {
	commits := graph("P:", "C:P", "D:C")
	rows, after := layoutRows(nil, graphTips{}, commits)
	if len(after) != 0 {
		t.Fatalf("lanes left open: %v", after)
	}
	checkLayout(t, nil, commits, rows, after)
	// Across pages the child's lane stays open: the page cannot know.
	first, open := layoutRows(nil, graphTips{}, commits[:1])
	second, after := layoutRows(open, graphTips{}, commits[1:])
	checkLayout(t, nil, commits[:1], first, open)
	checkLayout(t, open, commits[1:], second, after)
	if !reflect.DeepEqual(after, []lane{{Hash: "P"}}) {
		t.Fatalf("lanes after the second page = %v, want P", after)
	}
}
