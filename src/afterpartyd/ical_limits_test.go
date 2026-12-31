package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// A calendar made to keep the speaker busy: endless zone names are not looked up, and the work ends with its deadline.
func TestCalendarLimits(t *testing.T) {
	evil := "BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:1\nSUMMARY:x\nDTSTART;TZID=" + strings.Repeat("a/", 200000) + "b:20260301T100000\nEND:VEVENT\nEND:VCALENDAR\n"
	t0 := time.Now()
	if _, err := parseICS(t.Context(), evil, time.UTC); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(t0); d > time.Second {
		t.Errorf("zone name took %v", d)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := parseICS(ctx, evil, time.UTC); !errors.Is(err, context.Canceled) {
		t.Fatalf("goes on after the deadline: %v", err)
	}
}
