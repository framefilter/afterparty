package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Abruf der Briefing-Quellen: Wetter, Kalender, Podcast, Ortssuche.

// ---- Abruf ----

func (b *briefing) get(ctx context.Context, u string, hdr map[string]string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", radioBrowserUA)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("%s: %s", req.URL.Host, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

func (b *briefing) getJSON(ctx context.Context, u string, v any) error {
	body, err := b.get(ctx, u, nil)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, v)
}

// ---- Wetter und Warnungen ----

// WMO-Wettercodes (Open-Meteo)
func weatherText(code int, lang string) string {
	m := map[int]tr{
		0: {"klar", "clear"}, 1: {"überwiegend klar", "mainly clear"}, 2: {"teils bewölkt", "partly cloudy"}, 3: {"bedeckt", "overcast"},
		45: {"neblig", "foggy"}, 48: {"neblig mit Reif", "foggy with rime"},
		51: {"leichter Nieselregen", "light drizzle"}, 53: {"Nieselregen", "drizzle"}, 55: {"starker Nieselregen", "dense drizzle"},
		56: {"gefrierender Nieselregen", "freezing drizzle"}, 57: {"gefrierender Nieselregen", "freezing drizzle"},
		61: {"leichter Regen", "light rain"}, 63: {"Regen", "rain"}, 65: {"starker Regen", "heavy rain"},
		66: {"gefrierender Regen", "freezing rain"}, 67: {"gefrierender Regen", "freezing rain"},
		71: {"leichter Schneefall", "light snow"}, 73: {"Schneefall", "snow"}, 75: {"starker Schneefall", "heavy snow"}, 77: {"Schneegriesel", "snow grains"},
		80: {"leichte Regenschauer", "light showers"}, 81: {"Regenschauer", "showers"}, 82: {"heftige Regenschauer", "violent showers"},
		85: {"Schneeschauer", "snow showers"}, 86: {"starke Schneeschauer", "heavy snow showers"},
		95: {"Gewitter", "thunderstorms"}, 96: {"Gewitter mit Hagel", "thunderstorms with hail"}, 99: {"Gewitter mit Hagel", "thunderstorms with hail"},
	}
	if t, ok := m[code]; ok {
		return t.in(lang)
	}
	return ""
}

func roundInt(v float64) int {
	if v < 0 {
		return -int(-v + 0.5)
	}
	return int(v + 0.5)
}

// weatherQuery: Abfrage bei Open-Meteo in den gewählten Einheiten und ab wann es windig ist.
func weatherQuery(set BriefingSettings) (url.Values, float64) {
	q := url.Values{
		"latitude": {strconv.FormatFloat(set.Lat, 'f', 4, 64)}, "longitude": {strconv.FormatFloat(set.Lon, 'f', 4, 64)},
		"current":  {"temperature_2m,weather_code,wind_speed_10m"},
		"daily":    {"weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max"},
		"timezone": {"auto"}, "forecast_days": {"1"},
	}
	if set.Units == "imperial" {
		q.Set("temperature_unit", "fahrenheit")
		q.Set("wind_speed_unit", "mph")
		return q, 25 // mph
	}
	return q, 40 // km/h
}

func (b *briefing) weather(ctx context.Context, set BriefingSettings) (string, error) {
	if set.Lat == 0 && set.Lon == 0 {
		return "", uiErrorf("no location set", "kein Ort eingestellt")
	}
	q, windy := weatherQuery(set)
	var r struct {
		Current struct {
			Temp float64 `json:"temperature_2m"`
			Code int     `json:"weather_code"`
			Wind float64 `json:"wind_speed_10m"`
		} `json:"current"`
		Daily struct {
			Code []int     `json:"weather_code"`
			Max  []float64 `json:"temperature_2m_max"`
			Min  []float64 `json:"temperature_2m_min"`
			Rain []*int    `json:"precipitation_probability_max"`
		} `json:"daily"`
	}
	if err := b.getJSON(ctx, b.base["meteo"]+"/v1/forecast?"+q.Encode(), &r); err != nil {
		return "", err
	}
	if len(r.Daily.Max) == 0 || len(r.Daily.Min) == 0 {
		return "", uiErrorf("Open-Meteo: no forecast", "Open-Meteo: keine Vorhersage")
	}
	l := set.Lang
	deg := func(v float64) string { return strconv.Itoa(roundInt(v)) }
	var sb strings.Builder
	sb.WriteString(weatherIntro(set))
	unit := map[bool]string{true: " Fahrenheit"}[set.Units == "imperial"]
	sb.WriteString(tr{"zurzeit " + deg(r.Current.Temp) + " Grad" + unit, "currently " + deg(r.Current.Temp) + " degrees" + unit}.in(l))
	if w := weatherText(r.Current.Code, l); w != "" {
		sb.WriteString(tr{" und ", " and "}.in(l) + w)
	}
	sb.WriteString(". ")
	sb.WriteString(tr{"Heute " + deg(r.Daily.Min[0]) + " bis " + deg(r.Daily.Max[0]) + " Grad", "Today " + deg(r.Daily.Min[0]) + " to " + deg(r.Daily.Max[0]) + " degrees"}.in(l))
	if len(r.Daily.Code) > 0 && r.Daily.Code[0] != r.Current.Code {
		if w := weatherText(r.Daily.Code[0], l); w != "" {
			sb.WriteString(", " + w)
		}
	}
	if len(r.Daily.Rain) > 0 && r.Daily.Rain[0] != nil {
		if p := *r.Daily.Rain[0]; p >= 20 {
			sb.WriteString(tr{", Regenwahrscheinlichkeit " + strconv.Itoa(p) + " Prozent", ", " + strconv.Itoa(p) + " percent chance of rain"}.in(l))
		}
	}
	sb.WriteString(".")
	if r.Current.Wind >= windy {
		sb.WriteString(tr{" Es ist windig.", " It is windy."}.in(l))
	}
	return sb.String(), nil
}

func weatherIntro(set BriefingSettings) string {
	if set.Place != "" {
		return tr{"Das Wetter in " + set.Place + ": ", "The weather in " + set.Place + ": "}.in(set.Lang)
	}
	return tr{"Das Wetter: ", "The weather: "}.in(set.Lang)
}

// ---- Kalender ----

func (b *briefing) calendar(ctx context.Context, it BriefItem, at time.Time, lang, clock string) (string, error) {
	evs, err := b.loadCalendar(ctx, it.URL, at.Location())
	if errors.Is(err, errCalURL) {
		return "", uiErrorf("calendar %q: no address", "Kalender %q: keine Adresse", it.Name)
	}
	if err != nil {
		return "", err
	}
	day := at.AddDate(0, 0, clamp(it.Days, 0, briefMaxDays))
	list := eventsOn(ctx, evs, day, at.Location())
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if it.Days == 0 { // heute: was schon vorbei ist, nicht mehr
		var keep []calEvent
		for _, e := range list {
			if e.AllDay || e.End.After(at) {
				keep = append(keep, e)
			}
		}
		list = keep
	}
	if len(list) == 0 {
		return "", nil // nichts vorzulesen
	}
	when := tr{"Heute", "Today"}
	switch it.Days {
	case 0:
	case 1:
		when = tr{"Morgen", "Tomorrow"}
	default:
		when = tr{"Am " + sayDate(day, "de"), "On " + sayDate(day, "en")}
	}
	label := ""
	if it.Name != "" {
		label = it.Name + ". "
	}
	var parts []string
	for _, e := range list {
		if len(parts) == 6 {
			parts = append(parts, tr{fmt.Sprintf("und %d weitere", len(list)-6), fmt.Sprintf("and %d more", len(list)-6)}.in(lang))
			break
		}
		if e.AllDay {
			parts = append(parts, e.Summary)
		} else {
			parts = append(parts, tr{"um ", "at "}.in(lang)+sayTime(e.Start, lang, clock)+" "+e.Summary)
		}
	}
	return label + when.in(lang) + ": " + strings.Join(parts, ", ") + ".", nil
}

// ---- Podcast (RSS) ----

func (b *briefing) podcast(ctx context.Context, it BriefItem) (string, error) {
	body, err := b.get(ctx, it.URL, nil)
	if err != nil {
		return "", err
	}
	var rss struct {
		Items []struct {
			PubDate   string `xml:"pubDate"`
			Enclosure struct {
				URL string `xml:"url,attr"`
			} `xml:"enclosure"`
		} `xml:"channel>item"`
	}
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.Strict = false
	if err := dec.Decode(&rss); err != nil {
		return "", uiErrorf("Podcast: %v", "Podcast: %v", err)
	}
	best, bestT := "", time.Time{}
	for _, item := range rss.Items {
		u := item.Enclosure.URL
		if u == "" {
			continue
		}
		t, _ := parseRSSDate(item.PubDate)
		if best == "" || t.After(bestT) {
			best, bestT = u, t
		}
	}
	if best == "" {
		return "", uiErrorf("podcast has no episode", "Podcast ohne Folge")
	}
	// BBC liefert http-Adressen, die auch über https gehen
	if strings.HasPrefix(best, "http://open.live.bbc.co.uk/") {
		best = "https://" + strings.TrimPrefix(strings.Replace(best, "/proto/http/", "/proto/https/", 1), "http://")
	}
	return best, nil
}

func parseRSSDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, f := range []string{time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST", time.RFC3339} {
		if t, err := time.Parse(f, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, uiErrorf("date %q", "Datum %q", s)
}

// Geocode: Ortssuche für die Oberfläche (Open-Meteo).
type geoPlace struct {
	Name    string  `json:"name"`
	Admin   string  `json:"admin"`
	Country string  `json:"country"`
	Code    string  `json:"countryCode"` // ISO 3166, z. B. US (die Oberfläche schlägt danach °F vor)
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
}

func (b *briefing) Geocode(q, lang string) ([]geoPlace, error) {
	q = strings.TrimSpace(q)
	if len([]rune(q)) < 2 {
		return nil, uiErrorf("at least 2 characters", "mindestens 2 Zeichen")
	}
	lang = briefLang(lang)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var r struct {
		Results []struct {
			Name    string  `json:"name"`
			Admin1  string  `json:"admin1"`
			Country string  `json:"country"`
			Code    string  `json:"country_code"`
			Lat     float64 `json:"latitude"`
			Lon     float64 `json:"longitude"`
		} `json:"results"`
	}
	u := b.base["geo"] + "/v1/search?" + url.Values{"name": {q}, "count": {"8"}, "language": {lang}, "format": {"json"}}.Encode()
	if err := b.getJSON(ctx, u, &r); err != nil {
		return nil, err
	}
	out := []geoPlace{}
	for _, x := range r.Results {
		out = append(out, geoPlace{x.Name, x.Admin1, x.Country, x.Code, x.Lat, x.Lon})
	}
	return out, nil
}

// fetchMax: how long one part may take
var fetchMax = 8 * time.Second

// fetchAll holt alle Abschnitte gleichzeitig, je höchstens 8 s; Reihenfolge wie items.
func (b *briefing) fetchAll(items []BriefItem, set BriefingSettings, ha HASettings, at time.Time) []briefSegment {
	segs := make([]briefSegment, len(items))
	type part struct {
		i   int
		seg briefSegment
	}
	done := make(chan part, len(items))
	for i, it := range items {
		segs[i] = briefSegment{Type: it.Type}
		segs[i].setErr(context.DeadlineExceeded)
		go func(i int, it BriefItem) {
			ctx, cancel := context.WithTimeout(context.Background(), fetchMax)
			defer cancel()
			done <- part{i, b.fetchItem(ctx, it, set, ha, at)}
		}(i, it)
	}
	late := time.After(fetchMax + time.Second) // whatever keeps one of them busy: the briefing (an alarm) goes on without it
	for range items {
		select {
		case p := <-done:
			segs[p.i] = p.seg
		case <-late:
			logf("Briefing: not everything was ready in time, going on without it")
			return segs
		}
	}
	return segs
}

// fetchItem holt den Abschnitt einer Quelle; ein Fehler steht im Abschnitt und im Log.
func (b *briefing) fetchItem(ctx context.Context, it BriefItem, set BriefingSettings, ha HASettings, at time.Time) briefSegment {
	seg := briefSegment{Type: it.Type}
	var err error
	switch it.Type {
	case "greeting":
		seg.Text = b.greeting(at, set.Lang, set.Clock)
	case "weather":
		seg.Text, err = b.weather(ctx, set)
	case "calendar":
		seg.Text, err = b.calendar(ctx, it, at, set.Lang, set.Clock)
	case "podcast":
		seg.Audio, err = b.podcast(ctx, it)
	case "ha":
		seg.Text, err = newHA(b.client, ha).template(ctx, it.Text)
	case "text":
		seg.Text = strings.TrimSpace(it.Text)
	}
	if err != nil {
		seg.setErr(err)
		logf("Briefing %s: %v", it.Type, err)
	}
	return seg
}
