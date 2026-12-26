package fugu

import (
	"context"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/docker/docker/client"
)

const (
	maxLine = 256 << 10
	// A heartbeat carries this much of the log, below the 4 MB a gRPC message may have.
	maxBatch = 1 << 20
	maxQueue = 4 << 20
)

type logLine struct{ at, text string }

// logQueue holds lines until the master has stored them. When it is full, reading waits: Docker
// keeps the rest.
type logQueue struct {
	mu     sync.Mutex
	lines  []logLine
	size   int
	taken  int
	path   string
	readTo string // the time of the last line the master has, as Docker writes it
}

func (q *logQueue) init(path string) {
	q.path = path
	raw, _ := os.ReadFile(path)
	q.readTo = string(raw)
}

func (q *logQueue) push(l logLine) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.size > 0 && q.size+len(l.text) > maxQueue {
		return false
	}
	q.lines = append(q.lines, l)
	q.size += len(l.text)
	return true
}

func (q *logQueue) position() (string, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.readTo, len(q.lines) == 0
}

// Lines returns the oldest lines. They stay here until Stored.
func (m *Manager) Lines() [][]byte {
	q := &m.log
	q.mu.Lock()
	defer q.mu.Unlock()
	var out [][]byte
	size := 0
	for _, l := range q.lines {
		if size += len(l.text); size > maxBatch && len(out) > 0 {
			break
		}
		out = append(out, []byte(l.text))
	}
	q.taken = len(out)
	return out
}

// Stored drops what Lines returned last, because the master has it.
func (m *Manager) Stored() {
	q := &m.log
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.taken == 0 {
		return
	}
	q.readTo = q.lines[q.taken-1].at
	for _, l := range q.lines[:q.taken] {
		q.size -= len(l.text)
	}
	q.lines = append([]logLine(nil), q.lines[q.taken:]...)
	q.taken = 0
	if err := writeFile(q.path, []byte(q.readTo)); err != nil && !os.IsNotExist(err) {
		log.Printf("[tako-agent] could not note how far Fugu's log was read: %v", err)
	}
}

// FollowLog reads Fugu's log for as long as the agent runs. The agent's own log never repeats it.
func (m *Manager) FollowLog(ctx context.Context) {
	last := "" // the newest line read, whether the master has it or not
	for ctx.Err() == nil {
		from, empty := m.log.position()
		if last == "" || empty && from > last {
			last = from
		}
		since, _ := time.Parse(time.RFC3339Nano, last)
		err := m.lines(ctx, since, func(at, line string) error {
			if at <= last || !strings.HasPrefix(line, "{") {
				return nil
			}
			for !m.log.push(logLine{at, line}) {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(time.Second):
				}
			}
			last = at
			return nil
		})
		if err != nil && ctx.Err() == nil && !client.IsErrNotFound(err) {
			log.Printf("[tako-agent] reading Fugu's log: %v", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(3 * time.Second):
		}
	}
}
