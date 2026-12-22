package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"kindle-inkos/internal/config"
)

func FetchCalendar(ctx context.Context, client *http.Client, cfg config.CalendarConfig, now time.Time, loc *time.Location) ([]CalendarEvent, string) {
	if !cfg.Enabled {
		return nil, ""
	}
	windowStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	windowEnd := windowStart.AddDate(0, 0, cfg.MaxDaysAhead+1)

	var events []CalendarEvent
	var errs []string

	icsHeaders := map[string]string{}
	if cfg.ICSAuthUser != "" {
		cred := base64.StdEncoding.EncodeToString([]byte(cfg.ICSAuthUser + ":" + cfg.ICSAuthPass))
		icsHeaders["Authorization"] = "Basic " + cred
	}
	for _, rawURL := range cfg.ICSURLs {
		rawURL = strings.TrimSpace(rawURL)
		if rawURL == "" {
			continue
		}
		body, err := doGet(ctx, client, rawURL, icsHeaders)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		parsed := ParseICS(string(body), windowStart, windowEnd, loc)
		events = append(events, parsed...)
	}

	// Load local events file if configured (great for offline schedules or simulator demo)
	if cfg.LocalEventsFile != "" {
		if b, err := os.ReadFile(cfg.LocalEventsFile); err == nil {
			var localEvs []CalendarEvent
			if json.Unmarshal(b, &localEvs) == nil {
				for _, ev := range localEvs {
					ev.Start = ev.Start.In(loc)
					if !ev.End.IsZero() {
						ev.End = ev.End.In(loc)
					}
					if ev.Start.Before(windowEnd) && (ev.End.IsZero() && !ev.Start.Before(windowStart) || !ev.End.Before(windowStart)) {
						events = append(events, ev)
					}
				}
			}
		}
	}

	sort.Slice(events, func(i, j int) bool {
		return events[i].Start.Before(events[j].Start)
	})
	return events, strings.Join(errs, "; ")
}

// ParseICS parses standard RFC 5545 iCalendar feeds (iCloud / Google / Feishu / DingTalk / CalDAV).
func ParseICS(content string, windowStart, windowEnd time.Time, loc *time.Location) []CalendarEvent {
	// Unfold RFC 5545 folded lines (\r\n followed by space or tab)
	content = strings.ReplaceAll(content, "\r\n", "\n")
	rawLines := strings.Split(content, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') && len(lines) > 0 {
			lines[len(lines)-1] += line[1:]
		} else {
			lines = append(lines, line)
		}
	}

	var out []CalendarEvent
	inEvent := false
	var (
		summary  string
		location string
		dtStart  time.Time
		dtEnd    time.Time
		allDay   bool
		rrule    string
	)

	flushEvent := func() {
		if summary == "" || dtStart.IsZero() {
			return
		}
		if dtEnd.IsZero() {
			if allDay {
				dtEnd = dtStart.AddDate(0, 0, 1)
			} else {
				dtEnd = dtStart.Add(time.Hour)
			}
		}
		dur := dtEnd.Sub(dtStart)
		if rrule == "" {
			if dtStart.Before(windowEnd) && dtEnd.After(windowStart) {
				out = append(out, CalendarEvent{
					Title:    unescapeICS(summary),
					Start:    dtStart,
					End:      dtEnd,
					AllDay:   allDay,
					Location: unescapeICS(location),
					Source:   "ICS",
				})
			}
			return
		}
		// Basic RRULE expansion (DAILY / WEEKLY / MONTHLY / YEARLY)
		expanded := expandSimpleRRule(dtStart, dur, rrule, windowStart, windowEnd, loc)
		for _, occ := range expanded {
			out = append(out, CalendarEvent{
				Title:    unescapeICS(summary),
				Start:    occ,
				End:      occ.Add(dur),
				AllDay:   allDay,
				Location: unescapeICS(location),
				Source:   "ICS",
			})
		}
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "BEGIN:VEVENT" {
			inEvent = true
			summary, location, rrule = "", "", ""
			dtStart, dtEnd = time.Time{}, time.Time{}
			allDay = false
			continue
		}
		if trimmed == "END:VEVENT" {
			if inEvent {
				flushEvent()
			}
			inEvent = false
			continue
		}
		if !inEvent {
			continue
		}
		colon := strings.IndexByte(trimmed, ':')
		if colon <= 0 {
			continue
		}
		keyPart := trimmed[:colon]
		val := trimmed[colon+1:]

		semi := strings.IndexByte(keyPart, ';')
		propName := keyPart
		params := ""
		if semi > 0 {
			propName = keyPart[:semi]
			params = keyPart[semi+1:]
		}

		switch strings.ToUpper(propName) {
		case "SUMMARY":
			summary = val
		case "LOCATION":
			location = val
		case "RRULE":
			rrule = val
		case "DTSTART":
			t, isDate := parseICSTime(val, params, loc)
			dtStart = t
			if isDate {
				allDay = true
			}
		case "DTEND":
			t, _ := parseICSTime(val, params, loc)
			dtEnd = t
		}
	}
	return out
}

func parseICSTime(val, params string, defaultLoc *time.Location) (time.Time, bool) {
	val = strings.TrimSpace(val)
	if len(val) == 8 && !strings.Contains(val, "T") {
		if t, err := time.ParseInLocation("20060102", val, defaultLoc); err == nil {
			return t, true
		}
	}
	if strings.HasSuffix(val, "Z") {
		if t, err := time.Parse("20060102T150405Z", val); err == nil {
			return t.In(defaultLoc), false
		}
	}
	loc := defaultLoc
	for _, p := range strings.Split(params, ";") {
		if strings.HasPrefix(strings.ToUpper(p), "TZID=") {
			tz := strings.Trim(p[5:], `"`)
			if l, err := time.LoadLocation(tz); err == nil {
				loc = l
			}
		}
	}
	if t, err := time.ParseInLocation("20060102T150405", val, loc); err == nil {
		return t.In(defaultLoc), false
	}
	return time.Time{}, false
}

func expandSimpleRRule(start time.Time, dur time.Duration, rrule string, winStart, winEnd time.Time, loc *time.Location) []time.Time {
	kv := map[string]string{}
	for _, part := range strings.Split(rrule, ";") {
		if eq := strings.IndexByte(part, '='); eq > 0 {
			kv[strings.ToUpper(part[:eq])] = part[eq+1:]
		}
	}
	freq := kv["FREQ"]
	interval := 1
	if iv, err := strconv.Atoi(kv["INTERVAL"]); err == nil && iv > 0 {
		interval = iv
	}
	maxCount := 500
	if c, err := strconv.Atoi(kv["COUNT"]); err == nil && c > 0 && c < maxCount {
		maxCount = c
	}
	var until time.Time
	if u := kv["UNTIL"]; u != "" {
		until, _ = parseICSTime(u, "", loc)
	}

	var res []time.Time
	cur := start
	for i := 0; i < maxCount; i++ {
		if !until.IsZero() && cur.After(until) {
			break
		}
		if cur.After(winEnd) {
			break
		}
		if cur.Add(dur).After(winStart) && cur.Before(winEnd) {
			res = append(res, cur)
		}
		switch freq {
		case "DAILY":
			cur = cur.AddDate(0, 0, interval)
		case "WEEKLY":
			cur = cur.AddDate(0, 0, 7*interval)
		case "MONTHLY":
			cur = cur.AddDate(0, interval, 0)
		case "YEARLY":
			cur = cur.AddDate(interval, 0, 0)
		default:
			return res
		}
	}
	return res
}

func unescapeICS(s string) string {
	r := strings.NewReplacer(`\,`, `,`, `\;`, `;`, `\n`, " ", `\N`, " ", `\\`, `\`)
	return strings.TrimSpace(r.Replace(s))
}
