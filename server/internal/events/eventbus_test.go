package events_test

import (
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
)

func TestEventBusPubSub(t *testing.T) {
	bus := events.NewBus()
	sub := bus.Subscribe()
	defer bus.Unsubscribe(sub)

	bus.Publish(events.Event{
		Type: events.EventNodeStatusChanged,
		Payload: map[string]string{
			"node_id": "test-node",
			"status":  "online",
		},
	})

	select {
	case ev := <-sub:
		if ev.Type != events.EventNodeStatusChanged {
			t.Errorf("expected EventNodeStatusChanged, got %s", ev.Type)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("timed out waiting for event")
	}
}

// #321: a subscriber that missed an event must be able to tell.
func TestSlowSubscriberIsClosed(t *testing.T) {
	bus := events.NewBus()
	slow, quick := bus.Subscribe(), bus.Subscribe()
	defer bus.Unsubscribe(quick)
	const published = 100
	for i := range published {
		bus.Publish(events.Event{Type: events.EventNodeMetrics, Payload: i})
		if ev := <-quick; ev.Payload != i {
			t.Fatalf("got %v, want %d", ev.Payload, i)
		}
	}
	got := 0
	for {
		select {
		case _, ok := <-slow:
			if ok {
				got++
				continue
			}
			if got == 0 || got >= published {
				t.Fatalf("got %d events before the close", got)
			}
			bus.Unsubscribe(slow) // must not close it twice
			return
		default:
			t.Fatalf("%d of %d events were dropped without a sign", published-got, published)
		}
	}
}
