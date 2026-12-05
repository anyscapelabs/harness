package schedule

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Cron struct {
	minute field
	hour   field
	dom    field
	month  field
	dow    field
}

type field struct {
	values map[int]bool
	star   bool
	min    int
	max    int
}

func Parse(expr string) (Cron, error) {
	parts := strings.Fields(strings.TrimSpace(expr))
	if len(parts) != 5 {
		return Cron{}, errors.New("cron must have 5 fields: minute hour day month weekday")
	}
	minute, err := parseField(parts[0], 0, 59)
	if err != nil {
		return Cron{}, fmt.Errorf("minute: %w", err)
	}
	hour, err := parseField(parts[1], 0, 23)
	if err != nil {
		return Cron{}, fmt.Errorf("hour: %w", err)
	}
	dom, err := parseField(parts[2], 1, 31)
	if err != nil {
		return Cron{}, fmt.Errorf("day: %w", err)
	}
	month, err := parseField(parts[3], 1, 12)
	if err != nil {
		return Cron{}, fmt.Errorf("month: %w", err)
	}
	dow, err := parseField(parts[4], 0, 7)
	if err != nil {
		return Cron{}, fmt.Errorf("weekday: %w", err)
	}
	if dow.values[7] {
		dow.values[0] = true
	}
	return Cron{minute: minute, hour: hour, dom: dom, month: month, dow: dow}, nil
}

func Next(expr string, after time.Time, loc *time.Location) (time.Time, error) {
	cron, err := Parse(expr)
	if err != nil {
		return time.Time{}, err
	}
	return cron.Next(after, loc)
}

func (c Cron) Next(after time.Time, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	start := after.In(loc).Truncate(time.Minute).Add(time.Minute)
	limit := start.AddDate(4, 0, 0)
	for t := start; t.Before(limit); {
		if !c.month.values[int(t.Month())] {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc)
			continue
		}
		if !c.dayMatches(t) {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
			continue
		}
		if !c.hour.values[t.Hour()] {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, loc)
			continue
		}
		if !c.minute.values[t.Minute()] {
			t = t.Add(time.Minute)
			continue
		}
		return t, nil
	}
	return time.Time{}, errors.New("cron has no occurrence in the next 4 years")
}

func (c Cron) dayMatches(t time.Time) bool {
	domMatch := c.dom.values[t.Day()]
	dowMatch := c.dow.values[int(t.Weekday())]
	if c.dom.star && c.dow.star {
		return true
	}
	if c.dom.star {
		return dowMatch
	}
	if c.dow.star {
		return domMatch
	}
	return domMatch || dowMatch
}

func parseField(raw string, min, max int) (field, error) {
	out := field{values: make(map[int]bool), star: strings.TrimSpace(raw) == "*", min: min, max: max}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return field{}, errors.New("empty value")
		}
		step := 1
		base := part
		if value, rest, ok := strings.Cut(part, "/"); ok {
			base = value
			parsed, err := strconv.Atoi(rest)
			if err != nil || parsed <= 0 {
				return field{}, errors.New("invalid step")
			}
			step = parsed
		}
		start, end := min, max
		if base != "*" {
			if value, rest, ok := strings.Cut(base, "-"); ok {
				var err error
				start, err = parseValue(value, min, max)
				if err != nil {
					return field{}, err
				}
				end, err = parseValue(rest, min, max)
				if err != nil {
					return field{}, err
				}
			} else {
				parsed, err := parseValue(base, min, max)
				if err != nil {
					return field{}, err
				}
				start = parsed
				end = parsed
			}
		}
		if start > end {
			return field{}, errors.New("range start is after end")
		}
		for value := start; value <= end; value += step {
			out.values[value] = true
		}
	}
	if len(out.values) == 0 {
		return field{}, errors.New("no values")
	}
	return out, nil
}

func parseValue(raw string, min, max int) (int, error) {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, errors.New("invalid number")
	}
	if value < min || value > max {
		return 0, fmt.Errorf("value %d out of range %d-%d", value, min, max)
	}
	return value, nil
}
