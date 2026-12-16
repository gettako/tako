package orchestrator

import (
	"testing"
	"time"
)

func TestMatchCronPart(t *testing.T) {
	cases := []struct {
		part string
		val  int
		want bool
	}{
		{"*", 7, true},
		{" * ", 7, true},
		{"*/5", 10, true},
		{"*/5", 11, false},
		{"*/0", 0, false}, // invalid step must not divide by zero
		{"*/abc", 5, false},
		{"1,2,3", 2, true},
		{"1,2,3", 4, false},
		{"1-5", 1, true},
		{"1-5", 5, true},
		{"1-5", 6, false},
		{"1-x", 2, false},
		{"1-2-3", 2, false},
		{"10", 10, true},
		{"10", 11, false},
		{"", 0, false},
		{"abc", 0, false},
	}
	for _, c := range cases {
		if got := MatchCronPart(c.part, c.val); got != c.want {
			t.Errorf("MatchCronPart(%q,%d)=%v want %v", c.part, c.val, got, c.want)
		}
	}
}

func TestMatchCron(t *testing.T) {
	// 2026-12-17 is a Thursday (dow 4)
	at := time.Date(2026, 12, 17, 3, 30, 0, 0, time.UTC)
	cases := []struct {
		sched string
		t     time.Time
		want  bool
	}{
		{"30 3 * * *", at, true},
		{"31 3 * * *", at, false},
		{"*/15 * * * *", at, true},
		{"30 3 17 12 4", at, true},
		{"30 3 17 12 5", at, false},
		{"* * * * 1-5", at, true},
		{"* * * * 0,6", at, false},
		{"@hourly", time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC), true},
		{"@hourly", at, false},
		{"@daily", time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), true},
		{"@midnight", time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), true},
		{"@weekly", time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), true}, // Sunday
		{"@weekly", time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), false},
		{"@monthly", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), true},
		{"@monthly", at, false},
		{"* * * *", at, false},     // too few fields
		{"* * * * * *", at, false}, // too many fields
		{"", at, false},
		{"  30   3 * * *  ", at, true},
	}
	for _, c := range cases {
		if got := MatchCron(c.sched, c.t); got != c.want {
			t.Errorf("MatchCron(%q)=%v want %v", c.sched, got, c.want)
		}
	}
}
