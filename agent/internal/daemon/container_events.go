package daemon

import (
	"sync"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// maxPendingContainerEvents bounds the queue if the master is unreachable for a long time.
const maxPendingContainerEvents = 100

// containerEventQueue holds container events until the next heartbeat takes them to the master.
type containerEventQueue struct {
	mu     sync.Mutex
	events []*takov1.ContainerEvent
}

func (q *containerEventQueue) push(e *takov1.ContainerEvent) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.events) >= maxPendingContainerEvents {
		q.events = q.events[1:]
	}
	q.events = append(q.events, e)
}

// drain returns the queued events and empties the queue.
func (q *containerEventQueue) drain() []*takov1.ContainerEvent {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.events
	q.events = nil
	return out
}

// requeue puts events back, ahead of newer ones, after a heartbeat that did not get through.
func (q *containerEventQueue) requeue(events []*takov1.ContainerEvent) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.events = append(append([]*takov1.ContainerEvent{}, events...), q.events...)
	if over := len(q.events) - maxPendingContainerEvents; over > 0 {
		q.events = q.events[over:]
	}
}
