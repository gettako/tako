package orchestrator

import "testing"

func TestBrokenYAMLLine(t *testing.T) {
	for _, tc := range []struct {
		content string
		want    int
	}{
		{"a: b: c\nd: 1\ne: 1\n", 1},
		{"x: 1\nhttp:\n  a:\n    b: 1\n   c: 2\n  d: 1\ne: 1\n", 5},
		{"a: 1\n\n\n   b: 1\nc: 1\n", 4},
		{"a: 1\nb\nc: 1\nd: 1\n", 2},
		{"a: 1\nb: @x\nc: 1\n", 2},
		{"a:\n  - x: 1\n   y: 2\nc: 1\n", 3},
		{"a: 'it's'\nb: 1\nc: 1\n", 1},
		// Never closed: the line that opens it.
		{"a: 1\nb: \"x\nc: 1\nd: 1\n", 2},
		{"http:\n  y: [1, 2\n  z: 1\nq: 1\n", 2},
		{"a: 1\r\nb: c: d\r\ne: 1\r\n", 2},
		{"a: [", 1},
	} {
		if got := brokenYAMLLine(tc.content); got != tc.want {
			t.Errorf("%q: line %d, want %d", tc.content, got, tc.want)
		}
	}
}
