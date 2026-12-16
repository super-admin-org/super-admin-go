package scheduling

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

var weekdays = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}

// describe says the common cron expressions in words, and returns "" for the
// others.
func describe(expression string, repeat time.Duration) string {
	fields := strings.Fields(expression)
	if len(fields) != 5 {
		return ""
	}
	when, isTime := describeTime(fields[0], fields[1])
	if when == "" {
		return ""
	}
	if repeat > 0 {
		if when != "Every minute" {
			return ""
		}
		when = every(int(repeat/time.Second), "second")
	}
	days, ok := describeDays(fields[2], fields[3], fields[4])
	switch {
	case !ok:
		return ""
	case isTime && days == "":
		return "Every day at " + when
	case isTime:
		return strings.ToUpper(days[:1]) + days[1:] + " at " + when
	case days == "":
		return when
	}

	return when + ", " + days
}

func every(n int, unit string) string {
	if n == 1 {
		return "Every " + unit
	}

	return fmt.Sprintf("Every %d %ss", n, unit)
}

// describeTime returns the times of a day, such as "08:00 and 20:00", or how
// often it is in the day.
func describeTime(minutes, hours string) (text string, isTime bool) {
	if hours == "*" {
		if minutes == "*" {
			return "Every minute", false
		}
		if n, ok := step(minutes); ok {
			return every(n, "minute"), false
		}
	}
	minute, err := strconv.Atoi(minutes)
	if err != nil {
		return "", false
	}
	if n, ok := step(hours); ok || hours == "*" {
		text = every(max(n, 1), "hour")
		if minute > 0 {
			text += fmt.Sprintf(" at minute %d", minute)
		}

		return text, false
	}
	list, ok := numbers(hours)
	if !ok {
		return "", false
	}
	times := make([]string, len(list))
	for i, hour := range list {
		times[i] = fmt.Sprintf("%02d:%02d", hour, minute)
	}

	return joined(times), true
}

// describeDays returns "" for every day.
func describeDays(days, months, week string) (text string, ok bool) {
	switch {
	case days == "*" && months == "*" && week == "*":
		return "", true
	case days == "*" && months == "*" && week == "1-5":
		return "on weekdays", true
	case days == "*" && months == "*":
		list, ok := numbers(week)
		names := make([]string, len(list))
		for i, day := range list {
			names[i] = "every " + weekdays[day%7]
		}

		return joined(names), ok
	case week != "*":
		return "", false
	}

	list, ok := numbers(days)
	if !ok {
		return "", false
	}
	names := make([]string, len(list))
	for i, day := range list {
		names[i] = strconv.Itoa(day)
	}
	if months == "*" {
		return "on day " + joined(names) + " of every month", true
	}
	list, ok = numbers(months)
	months = ""
	for _, month := range list {
		months += ", " + time.Month(month).String()
	}

	return "on day " + joined(names) + " of " + strings.TrimPrefix(months, ", "), ok
}

// step reads "*/5".
func step(field string) (int, bool) {
	text, ok := strings.CutPrefix(field, "*/")
	n, err := strconv.Atoi(text)

	return n, ok && err == nil && n > 0
}

// numbers reads "1,15".
func numbers(field string) ([]int, bool) {
	var list []int
	for text := range strings.SplitSeq(field, ",") {
		n, err := strconv.Atoi(text)
		if err != nil || n < 0 {
			return nil, false
		}
		list = append(list, n)
	}

	return list, true
}

func joined(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}

	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// until says how far away the next run is.
func until(d time.Duration) string {
	switch minutes := int(d.Round(time.Minute) / time.Minute); {
	case minutes < 1:
		return "in less than a minute"
	case minutes < 60:
		return "in " + count(minutes, "minute")
	case minutes < 48*60:
		return "in " + count((minutes+30)/60, "hour")
	default:
		return "in " + count((minutes+12*60)/(24*60), "day")
	}
}

func count(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}

	return fmt.Sprintf("%d %ss", n, unit)
}
