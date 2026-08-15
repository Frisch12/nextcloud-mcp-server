package calendar

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"nextcloud-mcp-go/internal/dav"
	"nextcloud-mcp-go/internal/nextcloud"
)

type service struct {
	reg *nextcloud.Registry
}

func calendarBasePath(nc *nextcloud.Client) string {
	return fmt.Sprintf("/remote.php/dav/calendars/%s", nc.Username())
}

// timezoneID is the IANA name written into TZID parameters. UTC needs no
// parameter — a bare value is unambiguous there.
func timezoneID(nc *nextcloud.Client) string {
	name := nc.Location().String()
	if name == "UTC" || name == "Local" {
		return ""
	}
	return name
}

// withTZID builds a property key carrying the timezone parameter, e.g.
// "DTSTART;TZID=Europe/Berlin".
func withTZID(prop, tzid string) string {
	if tzid == "" {
		return prop
	}
	return prop + ";TZID=" + tzid
}

// icalTime renders a timestamp argument for the given property. With a
// timezone configured the value is local and the key carries TZID; without one
// it is written as UTC. A local value under an unnamed zone would be a floating
// time, which every client is free to interpret in its own zone.
func icalTime(nc *nextcloud.Client, prop, value string) (key, val string) {
	tzid := timezoneID(nc)
	if tzid == "" {
		return prop, dav.FormatICalDateIn(value, nc.Location())
	}
	return withTZID(prop, tzid), dav.FormatICalLocalIn(value, nc.Location())
}

// startYear is the year the VTIMEZONE transitions are derived from.
func startYear(start string, loc *time.Location) int {
	if t, ok := dav.ParseNaiveTime(start, loc); ok {
		return t.In(loc).Year()
	}
	return time.Now().In(loc).Year()
}

// eventTime resolves a timestamp property of a parsed component, honouring the
// TZID parameter the parser preserved alongside it. Falls back to loc for
// floating values.
func eventTime(comp map[string]string, key string, loc *time.Location) time.Time {
	if tzid := comp[key+"_TZID"]; tzid != "" {
		if l, err := time.LoadLocation(tzid); err == nil {
			return parseICalTime(comp[key], l)
		}
	}
	return parseICalTime(comp[key], loc)
}

// dateOnly reduces an ISO datetime to its date part. Anything that is not a
// datetime is returned unchanged.
func dateOnly(s string) string {
	date, _, found := strings.Cut(s, "T")
	if !found {
		return s
	}
	return date
}

// occurrenceEnd is when an event stops being current. DTEND wins, then DURATION;
// without either RFC 5545 gives a date-only event one day and a timed event zero
// duration.
func occurrenceEnd(comp map[string]string, loc *time.Location) time.Time {
	if end := eventTime(comp, "DTEND", loc); !end.IsZero() {
		return end
	}
	start := eventTime(comp, "DTSTART", loc)
	if start.IsZero() {
		return time.Time{}
	}
	// An event may state its length as DURATION instead of DTEND. Ignoring it
	// would end the event the moment it starts, dropping a meeting that is
	// currently running from "upcoming" listings and availability lookups.
	if d, ok := dav.ParseICalDuration(comp["DURATION"]); ok {
		return start.Add(d)
	}
	if dav.IsICalDateOnly(comp["DTSTART"]) {
		return start.AddDate(0, 0, 1)
	}
	return start
}

// parseICalTime reads an iCalendar value. Values ending in Z are UTC; values
// without a designator are local wall-clock time and are read in loc, so that
// comparisons against wall-clock business hours line up.
func parseICalTime(s string, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.UTC
	}
	// Repeated properties are collected newline-separated by the parser; for a
	// timestamp only the first occurrence is meaningful.
	s, _, _ = strings.Cut(s, "\n")
	s = strings.TrimSpace(s)

	if t, err := time.Parse("20060102T150405Z", s); err == nil {
		return t.In(loc)
	}
	for _, layout := range []string{"20060102T150405", "20060102"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t
		}
	}
	return time.Time{}
}

func (s *service) listCalendars(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	body := dav.BuildPropfindBody("d:displayname", "d:resourcetype", "cs:getctag", "x1:calendar-color xmlns:x1=\"http://apple.com/ns/ical/\"")
	data, status, err := nc.DoXML("PROPFIND", calendarBasePath(nc)+"/", body, map[string]string{"Depth": "1"})
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusMultiStatus && status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	ms, err := dav.ParseMultistatus(data)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	calendars := []map[string]string{}
	basePath := calendarBasePath(nc) + "/"
	for _, r := range ms.Responses {
		if r.Href == basePath {
			continue
		}
		prop := dav.ExtractPropOK(r)
		if prop == nil || prop.ResourceType.Calendar == nil {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(r.Href, basePath), "/")
		calendars = append(calendars, map[string]string{
			"name":         name,
			"display_name": prop.DisplayName,
			"color":        prop.CalendarColor,
		})
	}
	out, _ := json.MarshalIndent(calendars, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) manageCalendar(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	action := req.GetString("action", "")
	calName := req.GetString("calendar_name", "")
	path := calendarBasePath(nc) + "/" + calName + "/"

	switch action {
	case "create":
		displayName := req.GetString("display_name", calName)
		desc := req.GetString("description", "")
		color := req.GetString("color", "#1976D2")
		body := dav.BuildMkcalendarBody(displayName, desc, color)
		_, status, err := nc.DoXML("MKCALENDAR", path, body, nil)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if status != http.StatusCreated && status != http.StatusOK {
			return mcp.NewToolResultError(fmt.Sprintf("HTTP %d creating calendar", status)), nil
		}
		return mcp.NewToolResultText(fmt.Sprintf("Calendar %q created", calName)), nil
	case "delete":
		_, status, err := nc.DoXML("DELETE", path, "", nil)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if status != http.StatusNoContent && status != http.StatusOK {
			return mcp.NewToolResultError(fmt.Sprintf("HTTP %d deleting calendar", status)), nil
		}
		return mcp.NewToolResultText(fmt.Sprintf("Calendar %q deleted", calName)), nil
	default:
		return mcp.NewToolResultError("action must be 'create' or 'delete'"), nil
	}
}

func (s *service) createEvent(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	uid := fmt.Sprintf("%d-event@nextcloud-mcp", time.Now().UnixNano())
	props := map[string]string{
		"UID":     uid,
		"SUMMARY": req.GetString("title", ""),
	}

	start := req.GetString("start_datetime", "")
	allDay := false
	if v, ok := req.GetArguments()["all_day"].(bool); ok {
		allDay = v
	}
	// Times are written as local values bound to the instance timezone, the
	// same way the Nextcloud clients store them. A bare UTC value would denote
	// the same instant but renders with the wrong wall-clock time wherever a
	// component skips the zone conversion (Nextcloud's search results do).
	var vtimezone string
	if allDay || dav.IsDateOnly(start) {
		// all_day together with a datetime would write DTSTART;VALUE=DATE with a
		// time in it — not a valid DATE — and the DTEND fallback below, which
		// parses dates only, would then leave the event without an end at all.
		start = dateOnly(start)
		props["DTSTART;VALUE=DATE"] = dav.FormatICalLocalIn(start, nc.Location())
		end := dateOnly(req.GetString("end_datetime", ""))
		if end == "" {
			// An all-day event without DTEND is skipped by every time-range
			// REPORT, making it invisible to listing and availability lookups.
			// DTEND is exclusive, so a single day ends on the next one.
			if t, err := time.ParseInLocation("2006-01-02", start, nc.Location()); err == nil {
				end = t.AddDate(0, 0, 1).Format("2006-01-02")
			}
		}
		if end != "" {
			props["DTEND;VALUE=DATE"] = dav.FormatICalLocalIn(end, nc.Location())
		}
	} else {
		k, v := icalTime(nc, "DTSTART", start)
		props[k] = v
		end := req.GetString("end_datetime", "")
		if end == "" {
			if t, err := time.Parse("2006-01-02T15:04:05", start); err == nil {
				end = t.Add(time.Hour).Format("2006-01-02T15:04:05")
			}
		}
		if end != "" {
			k, v := icalTime(nc, "DTEND", end)
			props[k] = v
		}
		vtimezone = dav.BuildVTimezone(nc.Location(), startYear(start, nc.Location()))
	}

	if v := req.GetString("description", ""); v != "" {
		props["DESCRIPTION"] = v
	}
	if v := req.GetString("location", ""); v != "" {
		props["LOCATION"] = v
	}
	if v := req.GetString("categories", ""); v != "" {
		props["CATEGORIES"] = v
	}
	if v := req.GetString("status", ""); v != "" {
		props["STATUS"] = v
	} else {
		props["STATUS"] = "CONFIRMED"
	}
	if v := req.GetString("recurrence_rule", ""); v != "" {
		props["RRULE"] = v
	}
	if v := req.GetString("attendees", ""); v != "" {
		for email := range strings.SplitSeq(v, ",") {
			email = strings.TrimSpace(email)
			if email != "" {
				props["ATTENDEE;CN="+email+";RSVP=TRUE"] = "mailto:" + email
			}
		}
	}

	eventComp := dav.BuildVEvent(props)
	reminderMin := 15
	if v := req.GetString("reminder_minutes", ""); v != "" {
		fmt.Sscanf(v, "%d", &reminderMin)
	}
	if reminderMin > 0 {
		eventComp += fmt.Sprintf("BEGIN:VALARM\r\nTRIGGER:-PT%dM\r\nACTION:DISPLAY\r\nDESCRIPTION:Reminder\r\nEND:VALARM\r\n", reminderMin)
	}
	ical := dav.WrapCalendarWithTZ(eventComp, vtimezone)
	calPath := fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), req.GetString("calendar_name", ""), uid)
	headers := map[string]string{"Content-Type": "text/calendar; charset=utf-8"}
	_, status, err := nc.DoRaw("PUT", calPath, []byte(ical), headers)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusCreated && status != http.StatusNoContent && status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d creating event", status)), nil
	}
	return mcp.NewToolResultText(fmt.Sprintf("Event created: %s (UID: %s)", req.GetString("title", ""), uid)), nil
}

func (s *service) listEvents(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	var tr *dav.TimeRange
	startDate := req.GetString("start_date", "")
	endDate := req.GetString("end_date", "")
	if startDate != "" && endDate != "" {
		tr = &dav.TimeRange{
			Start: strings.ReplaceAll(startDate, "-", "") + "T000000Z",
			End:   strings.ReplaceAll(endDate, "-", "") + "T235959Z",
		}
	}

	body := dav.BuildCalendarQueryBody("VEVENT", tr)
	calPath := fmt.Sprintf("%s/%s/", calendarBasePath(nc), req.GetString("calendar_name", ""))
	data, status, err := nc.DoXML("REPORT", calPath, body, map[string]string{"Depth": "1"})
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusMultiStatus && status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}

	ms, err := dav.ParseMultistatus(data)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	events := []map[string]string{}
	for _, r := range ms.Responses {
		prop := dav.ExtractPropOK(r)
		if prop == nil || prop.CalendarData == "" {
			continue
		}
		parsed := dav.ParseICalEvents(prop.CalendarData)
		for _, e := range parsed {
			e["etag"] = prop.Etag
			e["href"] = r.Href
			events = append(events, e)
		}
	}
	out, _ := json.MarshalIndent(events, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) getEvent(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	path := fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), req.GetString("calendar_name", ""), req.GetString("event_uid", ""))
	data, status, err := nc.DoRaw("GET", path, nil, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status == http.StatusNotFound {
		return mcp.NewToolResultError("Event not found"), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d", status)), nil
	}
	events := dav.ParseICalEvents(string(data))
	if len(events) == 0 {
		return mcp.NewToolResultError("No VEVENT found in response"), nil
	}
	out, _ := json.MarshalIndent(events[0], "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) updateEvent(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	path := fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), req.GetString("calendar_name", ""), req.GetString("event_uid", ""))

	data, status, err := nc.DoRaw("GET", path, nil, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d fetching event", status)), nil
	}

	updates := map[string]string{}
	needsVTimezone := false
	// The tool accepts both datetimes and date-only values here; a date must
	// keep VALUE=DATE and must not gain a TZID, which RFC 5545 disallows on
	// DATE values.
	setTime := func(prop, v string) {
		if dav.IsDateOnly(v) {
			updates[prop+";VALUE=DATE"] = dav.FormatICalLocalIn(v, nc.Location())
			return
		}
		k, val := icalTime(nc, prop, v)
		updates[k] = val
		needsVTimezone = needsVTimezone || timezoneID(nc) != ""
	}

	if v := req.GetString("title", ""); v != "" {
		updates["SUMMARY"] = v
	}
	if v := req.GetString("start_datetime", ""); v != "" {
		setTime("DTSTART", v)
	}
	if v := req.GetString("end_datetime", ""); v != "" {
		setTime("DTEND", v)
	}
	if v := req.GetString("description", ""); v != "" {
		updates["DESCRIPTION"] = v
	}
	if v := req.GetString("location", ""); v != "" {
		updates["LOCATION"] = v
	}
	if v := req.GetString("status", ""); v != "" {
		updates["STATUS"] = v
	}
	if v := req.GetString("categories", ""); v != "" {
		updates["CATEGORIES"] = v
	}

	updated := dav.UpdateICalComponent(string(data), "VEVENT", updates)
	if needsVTimezone {
		// The rewritten DTSTART now references a TZID; make sure the calendar
		// object actually defines it.
		updated = dav.EnsureVTimezone(updated, nc.Location(), time.Now().In(nc.Location()).Year())
	}
	headers := map[string]string{"Content-Type": "text/calendar; charset=utf-8"}
	_, status, err = nc.DoRaw("PUT", path, []byte(updated), headers)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusNoContent && status != http.StatusOK && status != http.StatusCreated {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d updating event", status)), nil
	}
	return mcp.NewToolResultText("Event updated"), nil
}

func (s *service) deleteEvent(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	path := fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), req.GetString("calendar_name", ""), req.GetString("event_uid", ""))
	_, status, err := nc.DoRaw("DELETE", path, nil, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusNoContent && status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d deleting event", status)), nil
	}
	return mcp.NewToolResultText("Event deleted"), nil
}

func (s *service) upcoming(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	days := 7
	if d := req.GetString("days_ahead", ""); d != "" {
		fmt.Sscanf(d, "%d", &days)
	}
	maxResults := 20
	if l := req.GetString("limit", ""); l != "" {
		fmt.Sscanf(l, "%d", &maxResults)
	}

	now := time.Now()
	tr := &dav.TimeRange{
		Start: dav.FormatICal(now),
		End:   dav.FormatICal(now.AddDate(0, 0, days)),
	}

	calName := req.GetString("calendar_name", "")
	var calNames []string
	if calName != "" {
		calNames = []string{calName}
	} else {
		propBody := dav.BuildPropfindBody("d:displayname", "d:resourcetype")
		pfData, _, _ := nc.DoXML("PROPFIND", calendarBasePath(nc)+"/", propBody, map[string]string{"Depth": "1"})
		if ms, err := dav.ParseMultistatus(pfData); err == nil {
			basePath := calendarBasePath(nc) + "/"
			for _, r := range ms.Responses {
				if r.Href == basePath {
					continue
				}
				prop := dav.ExtractPropOK(r)
				if prop != nil && prop.ResourceType.Calendar != nil {
					name := strings.TrimSuffix(strings.TrimPrefix(r.Href, basePath), "/")
					calNames = append(calNames, name)
				}
			}
		}
	}

	allEvents := []map[string]string{}
	body := dav.BuildCalendarQueryBody("VEVENT", tr)
	for _, cn := range calNames {
		calPath := fmt.Sprintf("%s/%s/", calendarBasePath(nc), cn)
		data, status, err := nc.DoXML("REPORT", calPath, body, map[string]string{"Depth": "1"})
		if err != nil || (status != http.StatusMultiStatus && status != http.StatusOK) {
			continue
		}
		ms, err := dav.ParseMultistatus(data)
		if err != nil {
			continue
		}
		for _, r := range ms.Responses {
			prop := dav.ExtractPropOK(r)
			if prop == nil || prop.CalendarData == "" {
				continue
			}
			for _, e := range dav.ParseICalEvents(prop.CalendarData) {
				// A recurring series whose master started long ago still matches
				// the time-range filter. With server-side expansion each
				// occurrence carries its own DTSTART, so drop what is already
				// over instead of presenting it as "upcoming". The cut-off is
				// the end, not the start — a meeting running right now and an
				// all-day event for today are still upcoming.
				if end := occurrenceEnd(e, nc.Location()); !end.IsZero() && end.Before(now) {
					continue
				}
				e["calendar"] = cn
				allEvents = append(allEvents, e)
			}
		}
	}

	sort.SliceStable(allEvents, func(i, j int) bool {
		return eventTime(allEvents[i], "DTSTART", nc.Location()).
			Before(eventTime(allEvents[j], "DTSTART", nc.Location()))
	})
	if len(allEvents) > maxResults {
		allEvents = allEvents[:maxResults]
	}
	out, _ := json.MarshalIndent(allEvents, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) findAvailability(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	duration := 60
	fmt.Sscanf(req.GetString("duration_minutes", "60"), "%d", &duration)

	// Business hours and day boundaries are wall-clock concepts — everything
	// here runs in the instance timezone, not in UTC.
	loc := nc.Location()
	now := time.Now().In(loc)
	startDate := now
	endDate := now.AddDate(0, 0, 7)
	if sv := req.GetString("date_range_start", ""); sv != "" {
		if t, err := time.ParseInLocation("2006-01-02", sv, loc); err == nil {
			startDate = t
		}
	}
	if ev := req.GetString("date_range_end", ""); ev != "" {
		if t, err := time.ParseInLocation("2006-01-02", ev, loc); err == nil {
			// date_range_end is inclusive, matching nc_calendar_list_events.
			endDate = t.AddDate(0, 0, 1)
		}
	}

	bhStart := 9
	bhEnd := 17
	if sv := req.GetString("business_hours_start", ""); sv != "" {
		fmt.Sscanf(sv, "%d", &bhStart)
	}
	if sv := req.GetString("business_hours_end", ""); sv != "" {
		fmt.Sscanf(sv, "%d", &bhEnd)
	}

	tr := &dav.TimeRange{
		Start: dav.FormatICal(startDate),
		End:   dav.FormatICal(endDate),
	}

	propBody := dav.BuildPropfindBody("d:displayname", "d:resourcetype")
	pfData, pfStatus, pfErr := nc.DoXML("PROPFIND", calendarBasePath(nc)+"/", propBody, map[string]string{"Depth": "1"})
	if pfErr != nil {
		return mcp.NewToolResultError(pfErr.Error()), nil
	}
	if pfStatus != http.StatusMultiStatus && pfStatus != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d listing calendars", pfStatus)), nil
	}

	var busySlots []struct{ start, end time.Time }
	if ms, err := dav.ParseMultistatus(pfData); err == nil {
		basePath := calendarBasePath(nc) + "/"
		body := dav.BuildCalendarQueryBody("VEVENT", tr)
		for _, r := range ms.Responses {
			if r.Href == basePath {
				continue
			}
			prop := dav.ExtractPropOK(r)
			if prop == nil || prop.ResourceType.Calendar == nil {
				continue
			}
			cn := strings.TrimSuffix(strings.TrimPrefix(r.Href, basePath), "/")
			calPath := fmt.Sprintf("%s/%s/", calendarBasePath(nc), cn)
			evData, _, _ := nc.DoXML("REPORT", calPath, body, map[string]string{"Depth": "1"})
			if evMs, err := dav.ParseMultistatus(evData); err == nil {
				for _, er := range evMs.Responses {
					ep := dav.ExtractPropOK(er)
					if ep == nil || ep.CalendarData == "" {
						continue
					}
					for _, ev := range dav.ParseICalEvents(ep.CalendarData) {
						evStart := eventTime(ev, "DTSTART", loc)
						evEnd := eventTime(ev, "DTEND", loc)
						if !evStart.IsZero() && !evEnd.IsZero() {
							busySlots = append(busySlots, struct{ start, end time.Time }{evStart, evEnd})
						}
					}
				}
			}
		}
	}

	freeSlots := []map[string]string{}
	for d := startDate; d.Before(endDate); d = d.AddDate(0, 0, 1) {
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			continue
		}
		dayStart := time.Date(d.Year(), d.Month(), d.Day(), bhStart, 0, 0, 0, d.Location())
		dayEnd := time.Date(d.Year(), d.Month(), d.Day(), bhEnd, 0, 0, 0, d.Location())
		cursor := dayStart

		for cursor.Add(time.Duration(duration)*time.Minute).Before(dayEnd) || cursor.Add(time.Duration(duration)*time.Minute).Equal(dayEnd) {
			slotEnd := cursor.Add(time.Duration(duration) * time.Minute)
			conflict := false
			for _, busy := range busySlots {
				if cursor.Before(busy.end) && slotEnd.After(busy.start) {
					conflict = true
					cursor = busy.end
					break
				}
			}
			if !conflict {
				freeSlots = append(freeSlots, map[string]string{
					"date":  cursor.Format("2006-01-02"),
					"start": cursor.Format("15:04"),
					"end":   slotEnd.Format("15:04"),
				})
				cursor = slotEnd
			}
		}
	}

	if len(freeSlots) > 20 {
		freeSlots = freeSlots[:20]
	}
	out, _ := json.MarshalIndent(freeSlots, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) bulkOperations(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	op := req.GetString("operation", "")
	calName := req.GetString("calendar_name", "")
	titleFilter := strings.ToLower(req.GetString("title_contains", ""))

	var tr *dav.TimeRange
	if sv, ev := req.GetString("start_date", ""), req.GetString("end_date", ""); sv != "" && ev != "" {
		tr = &dav.TimeRange{
			Start: strings.ReplaceAll(sv, "-", "") + "T000000Z",
			End:   strings.ReplaceAll(ev, "-", "") + "T235959Z",
		}
	}

	body := dav.BuildCalendarQueryBody("VEVENT", tr)
	calPath := fmt.Sprintf("%s/%s/", calendarBasePath(nc), calName)
	data, _, err := nc.DoXML("REPORT", calPath, body, map[string]string{"Depth": "1"})
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	ms, err := dav.ParseMultistatus(data)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	affected := 0
	for _, r := range ms.Responses {
		prop := dav.ExtractPropOK(r)
		if prop == nil || prop.CalendarData == "" {
			continue
		}
		events := dav.ParseICalEvents(prop.CalendarData)
		if len(events) == 0 {
			continue
		}
		ev := events[0]

		if titleFilter != "" && !strings.Contains(strings.ToLower(ev["SUMMARY"]), titleFilter) {
			continue
		}

		switch op {
		case "delete":
			_, dStatus, dErr := nc.DoRaw("DELETE", r.Href, nil, nil)
			if dErr == nil && (dStatus == http.StatusNoContent || dStatus == http.StatusOK) {
				affected++
			}
		case "update":
			updates := map[string]string{}
			if v := req.GetString("new_title", ""); v != "" {
				updates["SUMMARY"] = v
			}
			if v := req.GetString("new_description", ""); v != "" {
				updates["DESCRIPTION"] = v
			}
			if v := req.GetString("new_location", ""); v != "" {
				updates["LOCATION"] = v
			}
			if len(updates) > 0 {
				// prop.CalendarData may be the server's *expanded* form: with a
				// time range the query asks for recurrences to be resolved, which
				// strips RRULE and drops VTIMEZONE. Writing that back would turn a
				// series into a pile of single events, so the stored object is
				// fetched again and patched as it actually is.
				original, oStatus, oErr := nc.DoRaw("GET", r.Href, nil, nil)
				if oErr != nil || oStatus != http.StatusOK {
					continue
				}
				updated := dav.UpdateICalComponent(string(original), "VEVENT", updates)
				headers := map[string]string{"Content-Type": "text/calendar; charset=utf-8"}
				_, uStatus, uErr := nc.DoRaw("PUT", r.Href, []byte(updated), headers)
				if uErr == nil && (uStatus == http.StatusNoContent || uStatus == http.StatusOK || uStatus == http.StatusCreated) {
					affected++
				}
			}
		}
	}

	return mcp.NewToolResultText(fmt.Sprintf("Bulk %s: %d events affected", op, affected)), nil
}

func eventTools(s *service, ip mcp.ToolOption) []server.ServerTool {
	return []server.ServerTool{
		// ── nc_calendar_list ──
		{
			Tool: mcp.NewTool("nc_calendar_list",
				mcp.WithDescription("List all calendars"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				ip,
			),
			Handler: s.listCalendars,
		},

		// ── nc_calendar_manage ──
		{
			Tool: mcp.NewTool("nc_calendar_manage",
				mcp.WithDescription("Create or delete a calendar"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("action", mcp.Description("'create' or 'delete'"), mcp.Required()),
				mcp.WithString("calendar_name", mcp.Description("Calendar name (URL slug)"), mcp.Required()),
				mcp.WithString("display_name", mcp.Description("Display name (for create)")),
				mcp.WithString("description", mcp.Description("Calendar description (for create)")),
				mcp.WithString("color", mcp.Description("Hex color (for create, e.g., '#1976D2')")),
				ip,
			),
			Handler: s.manageCalendar,
		},

		// ── nc_calendar_create_event ──
		{
			Tool: mcp.NewTool("nc_calendar_create_event",
				mcp.WithDescription("Create a calendar event"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("calendar_name", mcp.Description("Calendar name (URL slug from nc_calendar_list, not the display name)"), mcp.Required()),
				mcp.WithString("title", mcp.Description("Event title"), mcp.Required()),
				mcp.WithString("start_datetime", mcp.Description("Start: ISO format '2025-01-15T14:00:00' or date-only '2025-01-15'"), mcp.Required()),
				mcp.WithString("end_datetime", mcp.Description("End datetime (optional, defaults to 1h after start)")),
				mcp.WithBoolean("all_day", mcp.Description("All-day event")),
				mcp.WithString("description", mcp.Description("Event description")),
				mcp.WithString("location", mcp.Description("Event location")),
				mcp.WithString("categories", mcp.Description("Comma-separated categories")),
				mcp.WithString("status", mcp.Description("CONFIRMED, TENTATIVE, or CANCELLED")),
				mcp.WithString("attendees", mcp.Description("Comma-separated email addresses")),
				mcp.WithString("recurrence_rule", mcp.Description("RFC5545 RRULE (e.g., 'FREQ=WEEKLY;COUNT=10')")),
				mcp.WithString("reminder_minutes", mcp.Description("Minutes before event for VALARM reminder (default 15)")),
				ip,
			),
			Handler: s.createEvent,
		},

		// ── nc_calendar_list_events ──
		{
			Tool: mcp.NewTool("nc_calendar_list_events",
				mcp.WithDescription("List events in a calendar within a date range"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("calendar_name", mcp.Description("Calendar name (URL slug from nc_calendar_list, not the display name)"), mcp.Required()),
				mcp.WithString("start_date", mcp.Description("Start date (YYYY-MM-DD)")),
				mcp.WithString("end_date", mcp.Description("End date (YYYY-MM-DD)")),
				ip,
			),
			Handler: s.listEvents,
		},

		// ── nc_calendar_get_event ──
		{
			Tool: mcp.NewTool("nc_calendar_get_event",
				mcp.WithDescription("Get a specific event by UID"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("calendar_name", mcp.Description("Calendar name (URL slug from nc_calendar_list, not the display name)"), mcp.Required()),
				mcp.WithString("event_uid", mcp.Description("Event UID (from nc_calendar_list_events)"), mcp.Required()),
				ip,
			),
			Handler: s.getEvent,
		},

		// ── nc_calendar_update_event ──
		{
			Tool: mcp.NewTool("nc_calendar_update_event",
				mcp.WithDescription("Update an existing event. Fetches current version, applies changes, and saves"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("calendar_name", mcp.Description("Calendar name (URL slug from nc_calendar_list, not the display name)"), mcp.Required()),
				mcp.WithString("event_uid", mcp.Description("Event UID (from nc_calendar_list_events)"), mcp.Required()),
				mcp.WithString("title", mcp.Description("New title")),
				mcp.WithString("start_datetime", mcp.Description("New start (ISO '2025-01-15T14:00:00' or date-only '2025-01-15')")),
				mcp.WithString("end_datetime", mcp.Description("New end datetime (same formats)")),
				mcp.WithString("description", mcp.Description("New description")),
				mcp.WithString("location", mcp.Description("New location")),
				mcp.WithString("status", mcp.Description("New status (CONFIRMED, TENTATIVE, or CANCELLED)")),
				mcp.WithString("categories", mcp.Description("New categories")),
				ip,
			),
			Handler: s.updateEvent,
		},

		// ── nc_calendar_delete_event ──
		{
			Tool: mcp.NewTool("nc_calendar_delete_event",
				mcp.WithDescription("Delete a calendar event"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("calendar_name", mcp.Description("Calendar name (URL slug from nc_calendar_list, not the display name)"), mcp.Required()),
				mcp.WithString("event_uid", mcp.Description("Event UID (from nc_calendar_list_events)"), mcp.Required()),
				ip,
			),
			Handler: s.deleteEvent,
		},

		// ── nc_calendar_upcoming ──
		{
			Tool: mcp.NewTool("nc_calendar_upcoming",
				mcp.WithDescription("Get upcoming events in the next N days across all calendars"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("days_ahead", mcp.Description("Number of days to look ahead (default 7)")),
				mcp.WithString("calendar_name", mcp.Description("Specific calendar URL slug (empty = all calendars)")),
				mcp.WithString("limit", mcp.Description("Max events to return (default 20)")),
				ip,
			),
			Handler: s.upcoming,
		},

		// ── nc_calendar_find_availability ──
		{
			Tool: mcp.NewTool("nc_calendar_find_availability",
				mcp.WithDescription("Find available time slots for scheduling meetings"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("duration_minutes", mcp.Description("Required meeting duration in minutes"), mcp.Required()),
				mcp.WithString("date_range_start", mcp.Description("Start date (YYYY-MM-DD, default today)")),
				mcp.WithString("date_range_end", mcp.Description("End date (YYYY-MM-DD, default +7 days)")),
				mcp.WithString("business_hours_start", mcp.Description("Business hours start (HH:MM, default 09:00)")),
				mcp.WithString("business_hours_end", mcp.Description("Business hours end (HH:MM, default 17:00)")),
				ip,
			),
			Handler: s.findAvailability,
		},

		// ── nc_calendar_bulk_operations ──
		{
			Tool: mcp.NewTool("nc_calendar_bulk_operations",
				mcp.WithDescription("Bulk update or delete events matching filter criteria"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("operation", mcp.Description("'delete' or 'update'"), mcp.Required()),
				mcp.WithString("calendar_name", mcp.Description("Calendar to operate on (URL slug from nc_calendar_list)"), mcp.Required()),
				mcp.WithString("title_contains", mcp.Description("Filter: title must contain this text")),
				mcp.WithString("categories", mcp.Description("Filter: comma-separated categories")),
				mcp.WithString("start_date", mcp.Description("Filter: events after this date (YYYY-MM-DD)")),
				mcp.WithString("end_date", mcp.Description("Filter: events before this date (YYYY-MM-DD)")),
				mcp.WithString("new_title", mcp.Description("For update: new title")),
				mcp.WithString("new_description", mcp.Description("For update: new description")),
				mcp.WithString("new_location", mcp.Description("For update: new location")),
				ip,
			),
			Handler: s.bulkOperations,
		},
	}
}

// Tools returns all calendar and task tools combined.
func Tools(reg *nextcloud.Registry) []server.ServerTool {
	s := &service{reg: reg}
	ip := mcp.WithString("instance", mcp.Description("Nextcloud instance name (optional, defaults to the default instance)"))
	return append(eventTools(s, ip), taskTools(s, ip)...)
}
