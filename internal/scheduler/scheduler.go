// Package scheduler calculates due civil-date slots and dispatches through the
// same durable claim as manual planning.
package scheduler

import (
	"context"
	"strconv"
	"time"

	"github.com/7innng/mornstack/internal/model"
)

type Slot struct {
	At         time.Time
	TargetDate string
}

func ParseClock(value string) (hour, minute int, err error) {
	if len(value) == 5 && value[2] == ':' {
		hour, hourErr := strconv.Atoi(value[:2])
		minute, minErr := strconv.Atoi(value[3:])
		if hourErr == nil && minErr == nil && hour >= 0 && hour < 24 && minute >= 0 && minute < 60 &&
			value[0] >= '0' && value[0] <= '9' && value[3] >= '0' && value[3] <= '9' {
			return hour, minute, nil
		}
	}
	return 0, 0, model.NewError(model.InvalidInput, "Nightly time must be HH:MM.")
}

// Due only returns slots whose target is today or tomorrow. The date is
// derived from the slot, not when a sleeping app happens to wake.
func Due(now, enabledSince time.Time, clock string) []Slot {
	hour, minute, err := ParseClock(clock)
	if err != nil || enabledSince.IsZero() {
		return nil
	}
	loc := now.Location()
	var due []Slot
	for _, day := range []time.Time{now.AddDate(0, 0, -1), now} {
		at := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, loc)
		if !at.After(now) && !at.Before(enabledSince) {
			due = append(due, Slot{At: at, TargetDate: day.AddDate(0, 0, 1).Format(model.DateLayout)})
		}
	}
	return due
}

// Run checks once on startup and periodically while the process is running.
// The first tick after wake evaluates elapsed civil-time slots.
func Run(ctx context.Context, interval time.Duration, tick func(context.Context)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tick(ctx)
		}
	}
}
