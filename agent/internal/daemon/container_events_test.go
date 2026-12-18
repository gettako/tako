package daemon

import (
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestContainerEventQueue(t *testing.T) {
	var q containerEventQueue
	q.push(&takov1.ContainerEvent{ContainerName: "a", Kind: "oom"})
	q.push(&takov1.ContainerEvent{ContainerName: "b", Kind: "oom"})
	got := q.drain()
	if len(got) != 2 || len(q.drain()) != 0 {
		t.Fatalf("drain must return both and empty the queue: %d", len(got))
	}
	// A heartbeat that fails puts them back in front of newer ones.
	q.push(&takov1.ContainerEvent{ContainerName: "c"})
	q.requeue(got)
	names := []string{}
	for _, e := range q.drain() {
		names = append(names, e.ContainerName)
	}
	if len(names) != 3 || names[0] != "a" || names[2] != "c" {
		t.Fatalf("order after requeue: %v", names)
	}
	// Bounded.
	for i := 0; i < maxPendingContainerEvents+20; i++ {
		q.push(&takov1.ContainerEvent{ContainerName: "x"})
	}
	if n := len(q.drain()); n != maxPendingContainerEvents {
		t.Fatalf("queue must be bounded, got %d", n)
	}
}
