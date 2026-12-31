package main

import (
	"context"
	"strings"
	"time"
)

var errCalURL = uiErrorf("not an http(s) address", "keine http(s)-Adresse")

// loadCalendar lädt eine iCal-Datei. "webcal://" ist https; andere Adressen als http(s) lehnt es ab (errCalURL).
func (b *briefing) loadCalendar(ctx context.Context, u string, loc *time.Location) ([]icsEvent, error) {
	u = strings.TrimSpace(u)
	if strings.HasPrefix(u, "webcal://") {
		u = "https://" + strings.TrimPrefix(u, "webcal://")
	}
	if !isHTTPURL(u) {
		return nil, errCalURL
	}
	body, err := b.get(ctx, u, nil)
	if err != nil {
		return nil, err
	}
	return parseICS(ctx, string(body), loc)
}
