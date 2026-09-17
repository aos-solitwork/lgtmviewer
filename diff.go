package main

import "html/template"

// dLimit bounds the Myers search depth. The trace is O(D^2), so a file that has
// been rewritten end to end would otherwise cost gigabytes; past the limit we
// fall back to reporting the whole file as replaced.
const dLimit = 2000

type opKind int

const (
	opEqual opKind = iota
	opDelete
	opInsert
)

type diffOp struct {
	kind opKind
	a, b int // line indices into old/new; -1 where not applicable
}

// diffLines computes a line-level diff. Common prefixes and suffixes are
// trimmed first, which keeps the Myers search short for the typical case of a
// few edits in a large file.
func diffLines(a, b []string) []diffOp {
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}

	ops := make([]diffOp, 0, len(a)+len(b))
	for i := 0; i < pre; i++ {
		ops = append(ops, diffOp{opEqual, i, i})
	}
	for _, o := range myers(a[pre:len(a)-suf], b[pre:len(b)-suf]) {
		switch o.kind {
		case opEqual:
			ops = append(ops, diffOp{opEqual, o.a + pre, o.b + pre})
		case opDelete:
			ops = append(ops, diffOp{opDelete, o.a + pre, -1})
		case opInsert:
			ops = append(ops, diffOp{opInsert, -1, o.b + pre})
		}
	}
	for i := 0; i < suf; i++ {
		ops = append(ops, diffOp{opEqual, len(a) - suf + i, len(b) - suf + i})
	}
	return ops
}

// myers is the greedy O(ND) algorithm, recording the frontier at each depth so
// the edit script can be recovered by walking back through it. Each snapshot
// keeps only the k range reachable at that depth.
func myers(a, b []string) []diffOp {
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil
	}
	max := n + m
	off := max + 1
	v := make([]int, 2*max+3)

	trace := make([][]int, 0, min(max, dLimit)+1)
	endD := -1
search:
	for d := 0; d <= max && d <= dLimit; d++ {
		trace = append(trace, append([]int(nil), v[off-d:off+d+1]...))
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				x = v[off+k+1]
			} else {
				x = v[off+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[off+k] = x
			if x >= n && y >= m {
				endD = d
				break search
			}
		}
	}
	if endD < 0 {
		// Search truncated: treat the region as wholly replaced.
		ops := make([]diffOp, 0, n+m)
		for i := 0; i < n; i++ {
			ops = append(ops, diffOp{opDelete, i, -1})
		}
		for j := 0; j < m; j++ {
			ops = append(ops, diffOp{opInsert, -1, j})
		}
		return ops
	}

	ops := make([]diffOp, 0, endD*2)
	x, y := n, m
	for d := endD; d >= 0; d-- {
		if d == 0 {
			// Depth zero is reachable only on the main diagonal, so all that
			// remains is to walk it back to the origin.
			for x > 0 && y > 0 {
				x--
				y--
				ops = append(ops, diffOp{opEqual, x, y})
			}
			break
		}
		vv := trace[d] // indexed by k+d, valid for k in [-d, d]
		k := x - y
		var prevK int
		if k == -d || (k != d && vv[k-1+d] < vv[k+1+d]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := vv[prevK+d]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			x--
			y--
			ops = append(ops, diffOp{opEqual, x, y})
		}
		if x > prevX {
			x--
			ops = append(ops, diffOp{opDelete, x, -1})
		} else {
			y--
			ops = append(ops, diffOp{opInsert, -1, y})
		}
	}

	for i, j := 0, len(ops)-1; i < j; i, j = i+1, j-1 {
		ops[i], ops[j] = ops[j], ops[i]
	}
	return ops
}

// RowKind classifies a side-by-side row.
type RowKind string

const (
	RowEqual    RowKind = "eq"
	RowModified RowKind = "mod"
	RowAdded    RowKind = "add"
	RowRemoved  RowKind = "del"
)

// Row is one line of the side-by-side view. A zero line number means the cell
// is filler, present only to keep the two columns aligned.
type Row struct {
	Kind   RowKind
	OldNum int
	NewNum int
	Old    template.HTML
	New    template.HTML
}

// buildRows turns an edit script into aligned rows. Runs of deletions and
// insertions that sit next to each other are zipped into "modified" rows, so a
// changed line appears opposite its replacement instead of in a block of
// removals stacked above a block of additions.
func buildRows(ops []diffOp, oldHTML, newHTML []template.HTML) []Row {
	rows := make([]Row, 0, len(ops))
	var dels, ins []int

	get := func(src []template.HTML, i int) template.HTML {
		if i >= 0 && i < len(src) {
			return src[i]
		}
		return ""
	}

	flush := func() {
		paired := min(len(dels), len(ins))
		for i := 0; i < paired; i++ {
			rows = append(rows, Row{
				Kind:   RowModified,
				OldNum: dels[i] + 1,
				NewNum: ins[i] + 1,
				Old:    get(oldHTML, dels[i]),
				New:    get(newHTML, ins[i]),
			})
		}
		for i := paired; i < len(dels); i++ {
			rows = append(rows, Row{
				Kind:   RowRemoved,
				OldNum: dels[i] + 1,
				Old:    get(oldHTML, dels[i]),
			})
		}
		for i := paired; i < len(ins); i++ {
			rows = append(rows, Row{
				Kind:   RowAdded,
				NewNum: ins[i] + 1,
				New:    get(newHTML, ins[i]),
			})
		}
		dels, ins = dels[:0], ins[:0]
	}

	for _, o := range ops {
		switch o.kind {
		case opDelete:
			dels = append(dels, o.a)
		case opInsert:
			ins = append(ins, o.b)
		case opEqual:
			flush()
			rows = append(rows, Row{
				Kind:   RowEqual,
				OldNum: o.a + 1,
				NewNum: o.b + 1,
				Old:    get(oldHTML, o.a),
				New:    get(newHTML, o.b),
			})
		}
	}
	flush()
	return rows
}
