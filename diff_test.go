package main

import (
	"math/rand"
	"strconv"
	"testing"
)

// applyOps reconstructs both sides from an edit script. If the script is valid,
// the deletions and equalities replay the old file exactly and the insertions
// and equalities replay the new one.
func applyOps(ops []diffOp, a, b []string) (gotA, gotB []string) {
	for _, o := range ops {
		switch o.kind {
		case opEqual:
			gotA = append(gotA, a[o.a])
			gotB = append(gotB, b[o.b])
		case opDelete:
			gotA = append(gotA, a[o.a])
		case opInsert:
			gotB = append(gotB, b[o.b])
		}
	}
	return
}

func eq(x, y []string) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

func checkRoundTrip(t *testing.T, a, b []string) {
	t.Helper()
	ops := diffLines(a, b)
	gotA, gotB := applyOps(ops, a, b)
	if !eq(gotA, a) {
		t.Fatalf("old side did not replay\n got %q\nwant %q", gotA, a)
	}
	if !eq(gotB, b) {
		t.Fatalf("new side did not replay\n got %q\nwant %q", gotB, b)
	}
	for _, o := range ops {
		if o.kind == opEqual && a[o.a] != b[o.b] {
			t.Fatalf("equal op over differing lines %q / %q", a[o.a], b[o.b])
		}
	}
}

func TestDiffEdgeCases(t *testing.T) {
	cases := []struct {
		name string
		a, b []string
	}{
		{"both empty", nil, nil},
		{"insert into empty", nil, []string{"x", "y"}},
		{"delete to empty", []string{"x", "y"}, nil},
		{"identical", []string{"a", "b", "c"}, []string{"a", "b", "c"}},
		{"replace middle", []string{"a", "b", "c"}, []string{"a", "B", "c"}},
		{"pure append", []string{"a"}, []string{"a", "b", "c"}},
		{"pure prepend", []string{"c"}, []string{"a", "b", "c"}},
		{"total rewrite", []string{"a", "b"}, []string{"x", "y", "z"}},
		{"duplicate lines", []string{"a", "a", "a"}, []string{"a", "a"}},
		{"blank lines", []string{"", "a", ""}, []string{"", "b", ""}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { checkRoundTrip(t, c.a, c.b) })
	}
}

func TestDiffRandomised(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 500; i++ {
		a := make([]string, rng.Intn(40))
		for j := range a {
			a[j] = strconv.Itoa(rng.Intn(8))
		}
		// Derive b by random edits so the two share realistic structure.
		var b []string
		for _, line := range a {
			switch rng.Intn(10) {
			case 0: // delete
			case 1: // replace
				b = append(b, strconv.Itoa(rng.Intn(8)))
			case 2: // insert before
				b = append(b, strconv.Itoa(rng.Intn(8)), line)
			default:
				b = append(b, line)
			}
		}
		checkRoundTrip(t, a, b)
	}
}

func TestBuildRowsZipsAdjacentRuns(t *testing.T) {
	a := []string{"keep", "one", "two", "three"}
	b := []string{"keep", "ONE", "TWO"}
	rows := buildRows(diffLines(a, b), lit(a), lit(b))

	var kinds []RowKind
	for _, r := range rows {
		kinds = append(kinds, r.Kind)
	}
	want := []RowKind{RowEqual, RowModified, RowModified, RowRemoved}
	if len(kinds) != len(want) {
		t.Fatalf("got %v rows, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("row %d: got %v, want %v (all: %v)", i, kinds[i], want[i], kinds)
		}
	}
	// A modified row must line the old line up against its replacement.
	if rows[1].OldNum != 2 || rows[1].NewNum != 2 {
		t.Fatalf("modified row misaligned: old=%d new=%d", rows[1].OldNum, rows[1].NewNum)
	}
	// The unpaired deletion gets filler on the right.
	if rows[3].NewNum != 0 {
		t.Fatalf("removed row should have filler on the new side, got %d", rows[3].NewNum)
	}
}

func TestBuildRowsAlignmentIsTotal(t *testing.T) {
	// Every line of both files must appear exactly once, in order: that is what
	// makes this a full-file view rather than a hunk view.
	a := []string{"1", "2", "3", "4", "5"}
	b := []string{"1", "x", "3", "y", "z", "5"}
	rows := buildRows(diffLines(a, b), lit(a), lit(b))

	var oldSeen, newSeen []int
	for _, r := range rows {
		if r.OldNum != 0 {
			oldSeen = append(oldSeen, r.OldNum)
		}
		if r.NewNum != 0 {
			newSeen = append(newSeen, r.NewNum)
		}
	}
	for i, n := range oldSeen {
		if n != i+1 {
			t.Fatalf("old line numbers out of order: %v", oldSeen)
		}
	}
	for i, n := range newSeen {
		if n != i+1 {
			t.Fatalf("new line numbers out of order: %v", newSeen)
		}
	}
	if len(oldSeen) != len(a) || len(newSeen) != len(b) {
		t.Fatalf("lines dropped: old %d/%d, new %d/%d", len(oldSeen), len(a), len(newSeen), len(b))
	}
}

func TestSplitLines(t *testing.T) {
	cases := map[string]int{
		"":           0,
		"a":          1,
		"a\n":        1,
		"a\nb":       2,
		"a\nb\n":     2,
		"a\r\nb\r\n": 2,
		"\n":         1,
		"a\n\n":      2,
	}
	for in, want := range cases {
		if got := len(splitLines(in)); got != want {
			t.Errorf("splitLines(%q) = %d lines, want %d", in, got, want)
		}
	}
}
