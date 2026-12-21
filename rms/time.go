package rms

import (
	"fmt"
	"time"
)

// TimeLayout is how RMS writes timestamps, in UTC and without a time zone, and how it
// expects the start_date and end_date query parameters of reports and logs.
const TimeLayout = "2006-01-02 15:04:05"

// FormatTime formats t for RMS's date parameters: in UTC, as TimeLayout.
func FormatTime(t time.Time) string {
	return t.UTC().Format(TimeLayout)
}

// ParseTime reads a timestamp from an RMS answer. RMS writes most as TimeLayout in
// UTC; ParseTime also accepts RFC 3339 and a bare date. An empty string gives the
// zero time.
func ParseTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	for _, layout := range []string{TimeLayout, time.RFC3339Nano, "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("rms: unknown time format %q", s)
}
