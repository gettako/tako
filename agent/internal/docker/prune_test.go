package docker

import "testing"

// Only untagged images may be pruned: tagged ones can belong to a service, and Docker keeps any
// image a container was created from.
func TestPruneOnlyAsksForDanglingImages(t *testing.T) {
	f := danglingImages()
	if got := f.Get("dangling"); len(got) != 1 || got[0] != "true" {
		t.Fatalf("filter: %v", got)
	}
}
