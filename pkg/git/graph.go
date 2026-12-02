package git

// The lane layout of the history graph (#548). It is a pure function over
// the commits of one page and the lanes the previous page left open, so the
// reader can lay out history a page at a time and keep nothing between
// calls: the lanes travel in the cursor.
//
// A lane waits for one commit: the parent that the line drawn in it leads
// to. No two lanes wait for the same commit, so the lanes after a row are
// exactly the distinct commits still awaited. A commit takes the lane that
// waits for it, or a new lane at the right when none does (a branch tip).
// Its first parent continues in its lane; any other parent that no lane
// awaits opens a lane at the right; a parent another lane already awaits
// joins that lane. A lane ends only at its commit, so in each row at most
// that one lane closes, and the lanes to its right move one place left.

// laneFlag records which tips a lane's line descends from.
type laneFlag uint8

const (
	// fromHead marks history reachable from HEAD.
	fromHead laneFlag = 1 << iota
	// fromUpstream marks history reachable from HEAD's upstream.
	fromUpstream
	// mainLine marks the first-parent line of the default branch.
	mainLine
	allLaneFlags = fromHead | fromUpstream | mainLine
)

// lane is one open line of the graph: the commit it waits for and what
// its line descends from.
type lane struct {
	Hash  string   `json:"h"`
	Flags laneFlag `json:"f,omitempty"`
}

// graphTips are the commits whose descendants the layout marks: HEAD, its
// upstream and the default branch. Each is a commit name or "".
type graphTips struct {
	Head     string `json:"h,omitempty"`
	Upstream string `json:"u,omitempty"`
	Main     string `json:"m,omitempty"`
}

func (t graphTips) flagsOf(hash string) laneFlag {
	var f laneFlag
	if hash == t.Head {
		f |= fromHead
	}
	if hash == t.Upstream {
		f |= fromUpstream
	}
	if hash == t.Main {
		f |= mainLine
	}
	return f
}

// unpublished reports flags of history HEAD has and its upstream lacks.
// Without an upstream nothing is unpublished: there is nothing to compare.
func (t graphTips) unpublished(f laneFlag) bool {
	return t.Upstream != "" && f&fromHead != 0 && f&fromUpstream == 0
}

// incoming reports flags of history the upstream has and HEAD lacks.
func (t graphTips) incoming(f laneFlag) bool {
	return t.Upstream != "" && f&fromUpstream != 0 && f&fromHead == 0
}

// historyCommit is one commit as the reader parses it.
type historyCommit struct {
	Hash    string
	Parents []string
	Author  string
	Time    int64
	Subject string
}

// EdgeKind says which part of a row an edge spans.
type EdgeKind string

const (
	// EdgePass crosses the row from its top to its bottom.
	EdgePass EdgeKind = "pass"
	// EdgeIn runs from the top of the row into the commit.
	EdgeIn EdgeKind = "in"
	// EdgeOut runs from the commit to the bottom of the row, towards a parent.
	EdgeOut EdgeKind = "out"
)

// GraphEdge is one line segment of a row. From is the lane at its upper
// end and To the lane at its lower end; for EdgeIn, To is the commit's
// lane, and for EdgeOut, From is.
type GraphEdge struct {
	From int      `json:"from"`
	To   int      `json:"to"`
	Kind EdgeKind `json:"kind"`
	// Main marks the default branch's first-parent line.
	Main bool `json:"main,omitempty"`
	// Incoming marks history the upstream has and HEAD lacks.
	Incoming bool `json:"incoming,omitempty"`
}

// GraphRow is one commit of the graph with its place and its edges.
type GraphRow struct {
	Hash    string   `json:"hash"`
	Parents []string `json:"parents"`
	Author  string   `json:"author"`
	// Time is the author date in Unix seconds.
	Time    int64       `json:"time"`
	Subject string      `json:"subject"`
	Lane    int         `json:"lane"`
	Edges   []GraphEdge `json:"edges"`
	// Main marks a commit on the default branch's first-parent line.
	Main bool `json:"main,omitempty"`
	// Unpublished marks a commit HEAD has and its upstream does not.
	Unpublished bool `json:"unpublished,omitempty"`
	// Incoming marks a commit the upstream has and HEAD does not.
	Incoming bool `json:"incoming,omitempty"`
}

// layoutRows lays out commits, newest first, below the lanes a previous
// page left open, and returns their rows and the lanes still open after
// the last one. It never changes lanes.
//
// A commit can arrive before one of its children when commit dates are
// skewed. Its child then finds no lane for it: within the page the edge is
// dropped, since a line cannot run upwards; across pages the lane stays
// open, because a page does not know the commits of the pages before it.
func layoutRows(lanes []lane, tips graphTips, commits []historyCommit) ([]GraphRow, []lane) {
	rows := make([]GraphRow, 0, len(commits))
	current := append([]lane(nil), lanes...)
	seen := make(map[string]bool, len(commits))
	for _, c := range commits {
		seen[c.Hash] = true
		node, flags := -1, tips.flagsOf(c.Hash)
		for i, l := range current {
			if l.Hash == c.Hash {
				node, flags = i, flags|l.Flags
				break
			}
		}
		row := GraphRow{
			Hash: c.Hash, Parents: c.Parents, Author: c.Author, Time: c.Time, Subject: c.Subject,
			Main: flags&mainLine != 0, Unpublished: tips.unpublished(flags), Incoming: tips.incoming(flags),
		}
		next := append([]lane(nil), current...)
		if node < 0 {
			node = len(current)
			next = append(next, lane{})
		} else {
			row.Edges = append(row.Edges, edge(node, node, EdgeIn, current[node].Flags, tips))
		}

		// Place the parents. The node's slot goes to the first parent no
		// lane awaits yet; out records each parent's slot in next.
		type out struct {
			slot  int
			flags laneFlag
		}
		var outs []out
		keep := false
		placed := map[string]bool{}
		for i, p := range c.Parents {
			if seen[p] || placed[p] {
				continue
			}
			placed[p] = true
			pf := flags
			if i > 0 {
				pf &^= mainLine
			}
			if j := indexOfLane(next, p); j >= 0 {
				next[j].Flags |= pf
				outs = append(outs, out{j, pf})
				continue
			}
			if !keep {
				keep = true
				next[node] = lane{Hash: p, Flags: pf}
				outs = append(outs, out{node, pf})
				continue
			}
			next = append(next, lane{Hash: p, Flags: pf})
			outs = append(outs, out{len(next) - 1, pf})
		}

		// Only the node's slot can close; the slots after it move left.
		below := func(slot int) int {
			if !keep && slot > node {
				return slot - 1
			}
			return slot
		}
		for i, l := range current {
			if i != node {
				row.Edges = append(row.Edges, edge(i, below(i), EdgePass, l.Flags, tips))
			}
		}
		for _, o := range outs {
			row.Edges = append(row.Edges, edge(node, below(o.slot), EdgeOut, o.flags, tips))
		}
		if !keep {
			next = append(next[:node], next[node+1:]...)
		}
		row.Lane = node
		rows = append(rows, row)
		current = next
	}
	return rows, current
}

func edge(from, to int, kind EdgeKind, flags laneFlag, tips graphTips) GraphEdge {
	return GraphEdge{From: from, To: to, Kind: kind, Main: flags&mainLine != 0, Incoming: tips.incoming(flags)}
}

func indexOfLane(lanes []lane, hash string) int {
	for i, l := range lanes {
		if l.Hash == hash {
			return i
		}
	}
	return -1
}
