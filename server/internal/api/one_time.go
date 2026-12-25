package api

import (
	"sync"
	"time"
)

// oneTime holds values that can each be taken once, until they expire. A restart drops them, which
// only costs a retry.
type oneTime[T any] struct {
	mu    sync.Mutex
	ttl   time.Duration
	items map[string]oneTimeItem[T]
}

type oneTimeItem[T any] struct {
	value   T
	expires time.Time
}

func newOneTime[T any](ttl time.Duration) *oneTime[T] {
	return &oneTime[T]{ttl: ttl, items: map[string]oneTimeItem[T]{}}
}

func (o *oneTime[T]) put(value T) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := time.Now()
	for id, old := range o.items {
		if now.After(old.expires) {
			delete(o.items, id)
		}
	}
	id := randomHexID(24)
	o.items[id] = oneTimeItem[T]{value: value, expires: now.Add(o.ttl)}
	return id
}

// take removes and returns the value, so each can be used once.
func (o *oneTime[T]) take(id string) (T, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	item, ok := o.items[id]
	delete(o.items, id)
	if !ok || time.Now().After(item.expires) {
		var none T
		return none, false
	}
	return item.value, true
}
