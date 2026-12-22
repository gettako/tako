package orchestrator

import (
	"slices"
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

func TestMatchCronPartSteps(t *testing.T) {
	for part, want := range map[string][]int{
		"1-30/5":   {1, 6, 11, 16, 21, 26},
		"5/15":     {5, 20, 35, 50},
		"0-10/5,7": {0, 5, 7, 10},
		"*/20":     {0, 20, 40},
	} {
		var got []int
		for val := range 60 {
			if MatchCronPart(part, val) {
				got = append(got, val)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q matches %v, want %v", part, got, want)
		}
	}
}

func TestValidateCron(t *testing.T) {
	valid := []string{
		"* * * * *",
		"0 * * * *",
		"*/5 * * * *",
		"30 14 1-15 1,6,12 0-6",
		"0 2 * * 1-5",
		"1-30/5 * * * *",
		"@hourly",
		"@daily",
		"@midnight",
		"@weekly",
		"@monthly",
	}
	for _, expr := range valid {
		if err := ValidateCron(expr); err != nil {
			t.Errorf("ValidateCron(%q) unexpected error: %v", expr, err)
		}
	}

	invalid := []string{
		"",
		"not a cron",
		"* * * *",
		"* * * * * *",
		"60 * * * *",
		"* 24 * * *",
		"* * 0 * *",
		"* * 32 * *",
		"* * * 13 *",
		"* * * * 7",
		"*/0 * * * *",
		"*/-5 * * * *",
		"10-5 * * * *",
		"abc * * * *",
		"@yearly_unknown",
		"1,,2 * * * *",
	}
	for _, expr := range invalid {
		if err := ValidateCron(expr); err == nil {
			t.Errorf("ValidateCron(%q) expected error, got nil", expr)
		}
	}
}
