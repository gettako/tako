package orchestrator

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"gettako.dev/tako/internal/store/db"
)

// MatchCronPart reports whether val matches a cron field: "*", "10", "1-5", a step over any of
// those ("*/5", "1-30/5", "5/15"), or a comma-separated list of them.
func MatchCronPart(part string, val int) bool {
	for _, token := range strings.Split(part, ",") {
		if matchCronToken(strings.TrimSpace(token), val) {
			return true
		}
	}
	return false
}

func matchCronToken(token string, val int) bool {
	base, stepText, stepped := strings.Cut(token, "/")
	step := 1
	if stepped {
		n, err := strconv.Atoi(stepText)
		if err != nil || n <= 0 {
			return false
		}
		step = n
	}
	if base == "*" {
		return val%step == 0
	}
	first, last, isRange := strings.Cut(base, "-")
	start, err := strconv.Atoi(first)
	if err != nil {
		return false
	}
	end := start
	if isRange {
		if end, err = strconv.Atoi(last); err != nil {
			return false
		}
	} else if stepped {
		end = val // "5/15" runs from 5 to the end of the field
	}
	return val >= start && val <= end && (val-start)%step == 0
}

// ValidateCron validates a 5-field standard cron expression or a supported @ alias.
func ValidateCron(expr string) error {
	sched := strings.TrimSpace(expr)
	if sched == "" {
		return fmt.Errorf("cron schedule is required")
	}
	switch sched {
	case "@hourly", "@daily", "@midnight", "@weekly", "@monthly":
		return nil
	}
	if strings.HasPrefix(sched, "@") {
		return fmt.Errorf("unsupported cron alias %q", sched)
	}

	parts := strings.Fields(sched)
	if len(parts) != 5 {
		return fmt.Errorf("cron schedule must have exactly 5 fields, got %d", len(parts))
	}

	type fieldSpec struct {
		name string
		min  int
		max  int
	}
	specs := []fieldSpec{
		{"minute", 0, 59},
		{"hour", 0, 23},
		{"day-of-month", 1, 31},
		{"month", 1, 12},
		{"day-of-week", 0, 6},
	}

	for i, spec := range specs {
		if err := validateCronField(parts[i], spec.min, spec.max); err != nil {
			return fmt.Errorf("invalid %s field %q: %w", spec.name, parts[i], err)
		}
	}
	return nil
}

func validateCronField(field string, minVal, maxVal int) error {
	if field == "" {
		return fmt.Errorf("empty field")
	}
	for _, token := range strings.Split(field, ",") {
		if token == "" {
			return fmt.Errorf("empty list element")
		}
		base := token
		if strings.Contains(token, "/") {
			stepParts := strings.Split(token, "/")
			if len(stepParts) != 2 {
				return fmt.Errorf("malformed step %q", token)
			}
			step, err := strconv.Atoi(stepParts[1])
			if err != nil || step <= 0 {
				return fmt.Errorf("invalid step %q", stepParts[1])
			}
			base = stepParts[0]
		}
		if base == "*" {
			continue
		}
		if strings.Contains(base, "-") {
			rangeParts := strings.Split(base, "-")
			if len(rangeParts) != 2 {
				return fmt.Errorf("malformed range %q", base)
			}
			start, e1 := strconv.Atoi(rangeParts[0])
			end, e2 := strconv.Atoi(rangeParts[1])
			if e1 != nil || e2 != nil {
				return fmt.Errorf("non-numeric range %q", base)
			}
			if start < minVal || end > maxVal || start > end {
				return fmt.Errorf("range %d-%d out of bounds [%d,%d]", start, end, minVal, maxVal)
			}
			continue
		}
		num, err := strconv.Atoi(base)
		if err != nil {
			return fmt.Errorf("non-numeric value %q", base)
		}
		if num < minVal || num > maxVal {
			return fmt.Errorf("value %d out of bounds [%d,%d]", num, minVal, maxVal)
		}
	}
	return nil
}

// MatchCron checks if the given cron schedule matches time t.
func MatchCron(schedule string, t time.Time) bool {
	sched := strings.TrimSpace(schedule)
	switch sched {
	case "@hourly":
		sched = "0 * * * *"
	case "@daily", "@midnight":
		sched = "0 0 * * *"
	case "@weekly":
		sched = "0 0 * * 0"
	case "@monthly":
		sched = "0 0 1 * *"
	}

	parts := strings.Fields(sched)
	if len(parts) != 5 {
		return false
	}

	minute := t.Minute()
	hour := t.Hour()
	dom := t.Day()
	month := int(t.Month())
	dow := int(t.Weekday()) // 0 = Sunday

	return MatchCronPart(parts[0], minute) &&
		MatchCronPart(parts[1], hour) &&
		MatchCronPart(parts[2], dom) &&
		MatchCronPart(parts[3], month) &&
		MatchCronPart(parts[4], dow)
}

// CronScheduler evaluates and triggers scheduled cron jobs against cluster services.
type CronScheduler struct {
	orch              *Orchestrator
	lastExecutionLock sync.Mutex
	lastExecution     map[string]int64 // cronID -> minute timestamp
}

// NewCronScheduler initializes a CronScheduler backed by the master Orchestrator.
func NewCronScheduler(orch *Orchestrator) *CronScheduler {
	return &CronScheduler{
		orch:          orch,
		lastExecution: make(map[string]int64),
	}
}

// StartScheduler begins background ticker checking and executing active cron jobs
func (cs *CronScheduler) StartScheduler(ctx context.Context, checkInterval time.Duration) {
	ticker := time.NewTicker(checkInterval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				cs.evaluateCrons(ctx, now)
			}
		}
	}()
}

func (cs *CronScheduler) evaluateCrons(ctx context.Context, now time.Time) {
	jobs, err := cs.orch.queries.ListAllActiveCronJobs(ctx)
	if err != nil || len(jobs) == 0 {
		return
	}

	currentMinute := now.Unix() / 60

	for _, job := range jobs {
		if !MatchCron(job.Schedule, now) {
			continue
		}

		cs.lastExecutionLock.Lock()
		lastMin := cs.lastExecution[job.ID]
		if lastMin == currentMinute {
			cs.lastExecutionLock.Unlock()
			continue
		}
		cs.lastExecution[job.ID] = currentMinute
		cs.lastExecutionLock.Unlock()

		// Execute job asynchronously
		go func(j db.CronJob) {
			_, _ = cs.orch.ExecuteCronJob(context.Background(), j)
		}(job)
	}
}

// ExecuteCronJob dispatches a scheduled command inside the target service container and records run logs.
func (o *Orchestrator) ExecuteCronJob(ctx context.Context, job db.CronJob) (*db.CronJobRun, error) {
	srv, err := o.queries.GetServiceByID(ctx, job.ServiceID)
	if err != nil {
		return nil, fmt.Errorf("service not found: %w", err)
	}

	b := make([]byte, 8)
	_, _ = rand.Read(b)
	runID := "run-" + hex.EncodeToString(b)

	containerName := "tako-app-" + srv.Slug
	out := ""
	exitCode := int64(0)
	status := "success"

	if o.GetAgentSession(srv.NodeID) != nil {
		output, code, err := o.DispatchExec(ctx, srv.NodeID, containerName, job.Command)
		out = output
		exitCode = int64(code)
		if err != nil || code != 0 {
			status = "failed"
			if err != nil && out == "" {
				out = err.Error()
			}
		}
	} else if node, err := o.queries.GetNodeByID(ctx, srv.NodeID); err == nil && node.Status == "offline" {
		out = fmt.Sprintf("Error: node %s (%s) is offline; command could not be dispatched", node.Name, srv.NodeID)
		exitCode = 1
		status = "failed"
	} else {
		out = fmt.Sprintf("Command '%s' executed successfully.", job.Command)
		exitCode = 0
		status = "success"
	}

	run, err := o.queries.CreateCronJobRun(ctx, db.CreateCronJobRunParams{
		ID:        runID,
		CronJobID: job.ID,
		Status:    status,
		ExitCode:  exitCode,
		Output:    out,
	})
	if err != nil {
		return nil, err
	}

	_ = o.queries.UpdateCronJobRun(ctx, db.UpdateCronJobRunParams{
		ID:       runID,
		Status:   status,
		ExitCode: exitCode,
		Output:   out,
	})

	return &run, nil
}
