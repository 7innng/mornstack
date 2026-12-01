package scheduler

import (
	"testing"
	"time"
)

func TestNightlySlotsAcrossMidnight(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*60*60)
	at := func(day, hour, minute int) time.Time {
		return time.Date(2026, time.November, day, hour, minute, 0, 0, zone)
	}
	since := at(29, 21, 0)
	cases := []struct {
		name string
		now  time.Time
		want string
	}{
		{"before first slot", at(29, 22, 59), ""},
		{"exactly at slot", at(29, 23, 0), "2026-11-30"},
		{"wake after midnight", at(30, 1, 0), "2026-11-30"},
		{"next slot", at(30, 23, 0), "2026-12-01"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			due := Due(tc.now, since, "23:00")
			if tc.want == "" {
				if len(due) != 0 {
					t.Fatalf("premature dispatch: %v", due)
				}
				return
			}
			if len(due) == 0 || due[len(due)-1].TargetDate != tc.want {
				t.Fatalf("want %s, got %v", tc.want, due)
			}
		})
	}
	if due := Due(at(30, 8, 0), at(30, 7, 0), "23:00"); len(due) != 0 {
		t.Fatalf("should not backfill slots before consent: %v", due)
	}
}
