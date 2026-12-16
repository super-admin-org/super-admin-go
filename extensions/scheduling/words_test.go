package scheduling

import (
	"testing"
	"time"
)

func TestDescribe(t *testing.T) {
	for expression, want := range map[string]string{
		"* * * * *":        "Every minute",
		"*/5 * * * *":      "Every 5 minutes",
		"0 * * * *":        "Every hour",
		"17 * * * *":       "Every hour at minute 17",
		"0 */6 * * *":      "Every 6 hours",
		"0 0 * * *":        "Every day at 00:00",
		"30 1,13 * * *":    "Every day at 01:30 and 13:30",
		"0 8 * * 1-5":      "On weekdays at 08:00",
		"0 8 * * 1":        "Every Monday at 08:00",
		"0 0 * * 0,6":      "Every Sunday and every Saturday at 00:00",
		"0 0 1,15 * *":     "On day 1 and 15 of every month at 00:00",
		"0 0 1 1,4,7,10 *": "On day 1 of January, April, July, October at 00:00",
		"*/5 * * * 1-5":    "Every 5 minutes, on weekdays",
		"5-10 * * * *":     "",
		"0 9-17 * * *":     "",
		"0 0 1 * 1":        "",
		"0 0 28-31 * *":    "",
		"0,30 * * * *":     "",
		"broken":           "",
	} {
		if got := describe(expression, 0); got != want {
			t.Errorf("describe(%q) = %q, want %q", expression, got, want)
		}
	}
	if got := describe("* * * * *", 10*time.Second); got != "Every 10 seconds" {
		t.Errorf("got %q", got)
	}
	if got := describe("* * * * *", time.Second); got != "Every second" {
		t.Errorf("got %q", got)
	}
}

func TestUntil(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Second: "in less than a minute", 20 * time.Second: "in less than a minute", time.Minute: "in 1 minute",
		59 * time.Minute: "in 59 minutes", 61 * time.Minute: "in 1 hour", 24 * time.Hour: "in 24 hours", 72 * time.Hour: "in 3 days",
	} {
		if got := until(d); got != want {
			t.Errorf("until(%s) = %q, want %q", d, got, want)
		}
	}
}
