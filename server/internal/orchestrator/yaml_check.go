package orchestrator

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// CheckYAML returns the first mistake in a YAML document, with its line where the parser knows it.
// It checks the syntax only: what a file may hold is checked where it is used.
func CheckYAML(content string) error {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		reason := yamlErrorLine.ReplaceAllString(err.Error(), "")
		return fmt.Errorf("line %d: %s", brokenYAMLLine(content), reason)
	}
	if doc.IsZero() {
		return nil
	}
	// A key that is there twice only shows when the document is decoded.
	var value any
	if err := doc.Decode(&value); err != nil {
		reason := err.Error()
		var typeErr *yaml.TypeError
		if errors.As(err, &typeErr) {
			reason = strings.Join(typeErr.Errors, "; ")
		}
		return errors.New(strings.TrimPrefix(reason, "yaml: "))
	}
	return nil
}

// yamlErrorLine is the start of an error of the YAML parser. The line in it is often the one where the
// block begins, and the first line has no number.
var yamlErrorLine = regexp.MustCompile(`^yaml: (?:line \d+: )?`)

// lineReader hands out one line at a time and counts them.
type lineReader struct {
	lines []string
	read  int
}

func (r *lineReader) Read(p []byte) (int, error) {
	if r.read == len(r.lines) {
		return 0, io.EOF
	}
	n := copy(p, r.lines[r.read])
	if r.lines[r.read] = r.lines[r.read][n:]; r.lines[r.read] == "" {
		r.read++
	}
	return n, nil
}

// brokenYAMLLine returns the line that breaks content: the one after the longest beginning that still
// parses. It goes back from where the parser gave up, which is seldom more than a line further. For a
// quote or bracket that is never closed it is the line that opens it.
func brokenYAMLLine(content string) int {
	const maxSteps = 50 // so that a large file cannot keep the server busy
	lines := strings.SplitAfter(strings.TrimSuffix(content, "\n"), "\n")
	r := &lineReader{lines: slices.Clone(lines)}
	var doc yaml.Node
	_ = yaml.NewDecoder(r).Decode(&doc) // only how far it read matters
	gaveUp := max(r.read, 1)
	for n := gaveUp; n > max(0, gaveUp-maxSteps); n-- {
		if yaml.Unmarshal([]byte(strings.Join(lines[:n-1], "")), &doc) == nil {
			return n
		}
	}
	return gaveUp
}
