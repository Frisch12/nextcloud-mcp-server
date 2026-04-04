package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func calendarBasePath(nc *NextcloudClient) string {
	return fmt.Sprintf("/remote.php/dav/calendars/%s", nc.username)
}

func registerCalendarTools(srv *server.MCPServer, reg *Registry) {
	ip := mcp.WithString("instance", mcp.Description("Nextcloud instance name (optional, uses default if omitted)"))

	// ── nc_calendar_list ──
	srv.AddTool(
		mcp.NewTool("nc_calendar_list",
			mcp.WithDescription("List all calendars"),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			body := buildPropfindBody("d:displayname", "d:resourcetype", "cs:getctag", "x1:calendar-color xmlns:x1=\"http://apple.com/ns/ical/\"")
			data, status, err := nc.doXML("PROPFIND", calendarBasePath(nc)+"/", body, map[string]string{"Depth": "1"})
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusMultiStatus && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
			}
			ms, err := parseMultistatus(data)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			var calendars []map[string]string
			basePath := calendarBasePath(nc) + "/"
			for _, r := range ms.Responses {
				if r.Href == basePath {
					continue
				}
				prop := extractPropOK(r)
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
		},
	)

	// ── nc_calendar_manage ──
	srv.AddTool(
		mcp.NewTool("nc_calendar_manage",
			mcp.WithDescription("Create or delete a calendar"),
			mcp.WithString("action", mcp.Description("'create' or 'delete'"), mcp.Required()),
			mcp.WithString("calendar_name", mcp.Description("Calendar name (URL slug)"), mcp.Required()),
			mcp.WithString("display_name", mcp.Description("Display name (for create)")),
			mcp.WithString("description", mcp.Description("Calendar description (for create)")),
			mcp.WithString("color", mcp.Description("Hex color (for create, e.g., '#1976D2')")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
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
				body := buildMkcalendarBody(displayName, desc, color)
				_, status, err := nc.doXML("MKCALENDAR", path, body, nil)
				if err != nil {
					return mcp.NewToolResultError(err.Error()), nil
				}
				if status != http.StatusCreated && status != http.StatusOK {
					return mcp.NewToolResultError(fmt.Sprintf("HTTP %d creating calendar", status)), nil
				}
				return mcp.NewToolResultText(fmt.Sprintf("Calendar %q created", calName)), nil
			case "delete":
				_, status, err := nc.doXML("DELETE", path, "", nil)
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
		},
	)

	// ── nc_calendar_create_event ──
	srv.AddTool(
		mcp.NewTool("nc_calendar_create_event",
			mcp.WithDescription("Create a calendar event"),
			mcp.WithString("calendar_name", mcp.Description("Calendar name"), mcp.Required()),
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
			mcp.WithString("reminder_minutes", mcp.Description("Minutes before event for reminder (default 15)")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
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
			if allDay || isDateOnly(start) {
				props["DTSTART;VALUE=DATE"] = formatICalDate(start)
				if end := req.GetString("end_datetime", ""); end != "" {
					props["DTEND;VALUE=DATE"] = formatICalDate(end)
				}
			} else {
				props["DTSTART"] = formatICalDate(start)
				end := req.GetString("end_datetime", "")
				if end == "" {
					if t, err := time.Parse("2006-01-02T15:04:05", start); err == nil {
						end = t.Add(time.Hour).Format("2006-01-02T15:04:05")
					}
				}
				if end != "" {
					props["DTEND"] = formatICalDate(end)
				}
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
				for _, email := range strings.Split(v, ",") {
					email = strings.TrimSpace(email)
					if email != "" {
						props["ATTENDEE;CN="+email+";RSVP=TRUE"] = "mailto:" + email
					}
				}
			}

			ical := wrapCalendar(buildVEvent(props))
			calPath := fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), req.GetString("calendar_name", ""), uid)
			headers := map[string]string{"Content-Type": "text/calendar; charset=utf-8"}
			_, status, err := nc.doRaw("PUT", calPath, []byte(ical), headers)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusCreated && status != http.StatusNoContent && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d creating event", status)), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Event created: %s (UID: %s)", req.GetString("title", ""), uid)), nil
		},
	)

	// ── nc_calendar_list_events ──
	srv.AddTool(
		mcp.NewTool("nc_calendar_list_events",
			mcp.WithDescription("List events in a calendar within a date range"),
			mcp.WithString("calendar_name", mcp.Description("Calendar name"), mcp.Required()),
			mcp.WithString("start_date", mcp.Description("Start date (YYYY-MM-DD)")),
			mcp.WithString("end_date", mcp.Description("End date (YYYY-MM-DD)")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			var tr *TimeRange
			startDate := req.GetString("start_date", "")
			endDate := req.GetString("end_date", "")
			if startDate != "" && endDate != "" {
				tr = &TimeRange{
					Start: strings.ReplaceAll(startDate, "-", "") + "T000000Z",
					End:   strings.ReplaceAll(endDate, "-", "") + "T235959Z",
				}
			}

			body := buildCalendarQueryBody("VEVENT", tr)
			calPath := fmt.Sprintf("%s/%s/", calendarBasePath(nc), req.GetString("calendar_name", ""))
			data, status, err := nc.doXML("REPORT", calPath, body, map[string]string{"Depth": "1"})
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusMultiStatus && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
			}

			ms, err := parseMultistatus(data)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			var events []map[string]string
			for _, r := range ms.Responses {
				prop := extractPropOK(r)
				if prop == nil || prop.CalendarData == "" {
					continue
				}
				parsed := parseICalEvents(prop.CalendarData)
				for _, e := range parsed {
					e["etag"] = prop.Etag
					e["href"] = r.Href
					events = append(events, e)
				}
			}
			out, _ := json.MarshalIndent(events, "", "  ")
			return mcp.NewToolResultText(string(out)), nil
		},
	)

	// ── nc_calendar_get_event ──
	srv.AddTool(
		mcp.NewTool("nc_calendar_get_event",
			mcp.WithDescription("Get a specific event by UID"),
			mcp.WithString("calendar_name", mcp.Description("Calendar name"), mcp.Required()),
			mcp.WithString("event_uid", mcp.Description("Event UID"), mcp.Required()),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			path := fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), req.GetString("calendar_name", ""), req.GetString("event_uid", ""))
			data, status, err := nc.doRaw("GET", path, nil, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status == http.StatusNotFound {
				return mcp.NewToolResultError("Event not found"), nil
			}
			if status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d", status)), nil
			}
			events := parseICalEvents(string(data))
			if len(events) == 0 {
				return mcp.NewToolResultError("No VEVENT found in response"), nil
			}
			out, _ := json.MarshalIndent(events[0], "", "  ")
			return mcp.NewToolResultText(string(out)), nil
		},
	)

	// ── nc_calendar_update_event ──
	srv.AddTool(
		mcp.NewTool("nc_calendar_update_event",
			mcp.WithDescription("Update an existing event. Fetches current version, applies changes, and saves"),
			mcp.WithString("calendar_name", mcp.Description("Calendar name"), mcp.Required()),
			mcp.WithString("event_uid", mcp.Description("Event UID"), mcp.Required()),
			mcp.WithString("title", mcp.Description("New title")),
			mcp.WithString("start_datetime", mcp.Description("New start datetime")),
			mcp.WithString("end_datetime", mcp.Description("New end datetime")),
			mcp.WithString("description", mcp.Description("New description")),
			mcp.WithString("location", mcp.Description("New location")),
			mcp.WithString("status", mcp.Description("New status")),
			mcp.WithString("categories", mcp.Description("New categories")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			path := fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), req.GetString("calendar_name", ""), req.GetString("event_uid", ""))

			// Fetch current
			data, status, err := nc.doRaw("GET", path, nil, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d fetching event", status)), nil
			}

			updates := map[string]string{}
			if v := req.GetString("title", ""); v != "" {
				updates["SUMMARY"] = v
			}
			if v := req.GetString("start_datetime", ""); v != "" {
				updates["DTSTART"] = formatICalDate(v)
			}
			if v := req.GetString("end_datetime", ""); v != "" {
				updates["DTEND"] = formatICalDate(v)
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

			updated := updateICalComponent(string(data), "VEVENT", updates)
			headers := map[string]string{"Content-Type": "text/calendar; charset=utf-8"}
			_, status, err = nc.doRaw("PUT", path, []byte(updated), headers)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusNoContent && status != http.StatusOK && status != http.StatusCreated {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d updating event", status)), nil
			}
			return mcp.NewToolResultText("Event updated"), nil
		},
	)

	// ── nc_calendar_delete_event ──
	srv.AddTool(
		mcp.NewTool("nc_calendar_delete_event",
			mcp.WithDescription("Delete a calendar event"),
			mcp.WithString("calendar_name", mcp.Description("Calendar name"), mcp.Required()),
			mcp.WithString("event_uid", mcp.Description("Event UID"), mcp.Required()),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			path := fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), req.GetString("calendar_name", ""), req.GetString("event_uid", ""))
			_, status, err := nc.doRaw("DELETE", path, nil, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusNoContent && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d deleting event", status)), nil
			}
			return mcp.NewToolResultText("Event deleted"), nil
		},
	)

	// ── nc_calendar_create_meeting ──
	srv.AddTool(
		mcp.NewTool("nc_calendar_create_meeting",
			mcp.WithDescription("Quick meeting creation with smart defaults"),
			mcp.WithString("title", mcp.Description("Meeting title"), mcp.Required()),
			mcp.WithString("date", mcp.Description("Date (YYYY-MM-DD)"), mcp.Required()),
			mcp.WithString("time", mcp.Description("Start time (HH:MM)"), mcp.Required()),
			mcp.WithString("duration_minutes", mcp.Description("Duration in minutes (default 60)")),
			mcp.WithString("calendar_name", mcp.Description("Calendar (default 'personal')")),
			mcp.WithString("attendees", mcp.Description("Comma-separated email addresses")),
			mcp.WithString("location", mcp.Description("Meeting location")),
			mcp.WithString("description", mcp.Description("Meeting description/agenda")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			calName := req.GetString("calendar_name", "personal")
			startStr := req.GetString("date", "") + "T" + req.GetString("time", "") + ":00"
			duration := 60
			if d := req.GetString("duration_minutes", ""); d != "" {
				fmt.Sscanf(d, "%d", &duration)
			}

			startTime, err := time.Parse("2006-01-02T15:04:05", startStr)
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Invalid date/time: %v", err)), nil
			}
			endTime := startTime.Add(time.Duration(duration) * time.Minute)

			uid := fmt.Sprintf("%d-meeting@nextcloud-mcp", time.Now().UnixNano())
			props := map[string]string{
				"UID":     uid,
				"SUMMARY": req.GetString("title", ""),
				"DTSTART": formatICal(startTime),
				"DTEND":   formatICal(endTime),
				"STATUS":  "CONFIRMED",
			}
			if v := req.GetString("location", ""); v != "" {
				props["LOCATION"] = v
			}
			if v := req.GetString("description", ""); v != "" {
				props["DESCRIPTION"] = v
			}
			if v := req.GetString("attendees", ""); v != "" {
				for _, email := range strings.Split(v, ",") {
					email = strings.TrimSpace(email)
					if email != "" {
						props["ATTENDEE;CN="+email+";RSVP=TRUE"] = "mailto:" + email
					}
				}
			}

			ical := wrapCalendar(buildVEvent(props))
			calPath := fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), calName, uid)
			headers := map[string]string{"Content-Type": "text/calendar; charset=utf-8"}
			_, status, err := nc.doRaw("PUT", calPath, []byte(ical), headers)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusCreated && status != http.StatusNoContent && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d creating meeting", status)), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Meeting created: %s on %s at %s (%d min)", req.GetString("title", ""), req.GetString("date", ""), req.GetString("time", ""), duration)), nil
		},
	)

	// ── nc_calendar_upcoming ──
	srv.AddTool(
		mcp.NewTool("nc_calendar_upcoming",
			mcp.WithDescription("Get upcoming events in the next N days across all calendars"),
			mcp.WithString("days_ahead", mcp.Description("Number of days to look ahead (default 7)")),
			mcp.WithString("calendar_name", mcp.Description("Specific calendar (empty = all calendars)")),
			mcp.WithString("limit", mcp.Description("Max events to return (default 20)")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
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
			tr := &TimeRange{
				Start: formatICal(now),
				End:   formatICal(now.AddDate(0, 0, days)),
			}

			// Get calendars to search
			calName := req.GetString("calendar_name", "")
			var calNames []string
			if calName != "" {
				calNames = []string{calName}
			} else {
				// List all calendars
				propBody := buildPropfindBody("d:displayname", "d:resourcetype")
				pfData, _, _ := nc.doXML("PROPFIND", calendarBasePath(nc)+"/", propBody, map[string]string{"Depth": "1"})
				if ms, err := parseMultistatus(pfData); err == nil {
					basePath := calendarBasePath(nc) + "/"
					for _, r := range ms.Responses {
						if r.Href == basePath {
							continue
						}
						prop := extractPropOK(r)
						if prop != nil && prop.ResourceType.Calendar != nil {
							name := strings.TrimSuffix(strings.TrimPrefix(r.Href, basePath), "/")
							calNames = append(calNames, name)
						}
					}
				}
			}

			var allEvents []map[string]string
			body := buildCalendarQueryBody("VEVENT", tr)
			for _, cn := range calNames {
				calPath := fmt.Sprintf("%s/%s/", calendarBasePath(nc), cn)
				data, status, err := nc.doXML("REPORT", calPath, body, map[string]string{"Depth": "1"})
				if err != nil || (status != http.StatusMultiStatus && status != http.StatusOK) {
					continue
				}
				ms, err := parseMultistatus(data)
				if err != nil {
					continue
				}
				for _, r := range ms.Responses {
					prop := extractPropOK(r)
					if prop == nil || prop.CalendarData == "" {
						continue
					}
					for _, e := range parseICalEvents(prop.CalendarData) {
						e["calendar"] = cn
						allEvents = append(allEvents, e)
					}
				}
			}

			if len(allEvents) > maxResults {
				allEvents = allEvents[:maxResults]
			}
			out, _ := json.MarshalIndent(allEvents, "", "  ")
			return mcp.NewToolResultText(string(out)), nil
		},
	)

	// ── nc_calendar_find_availability ──
	srv.AddTool(
		mcp.NewTool("nc_calendar_find_availability",
			mcp.WithDescription("Find available time slots for scheduling meetings"),
			mcp.WithString("duration_minutes", mcp.Description("Required meeting duration in minutes"), mcp.Required()),
			mcp.WithString("date_range_start", mcp.Description("Start date (YYYY-MM-DD, default today)")),
			mcp.WithString("date_range_end", mcp.Description("End date (YYYY-MM-DD, default +7 days)")),
			mcp.WithString("business_hours_start", mcp.Description("Business hours start (HH:MM, default 09:00)")),
			mcp.WithString("business_hours_end", mcp.Description("Business hours end (HH:MM, default 17:00)")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			duration := 60
			fmt.Sscanf(req.GetString("duration_minutes", "60"), "%d", &duration)

			now := time.Now()
			startDate := now
			endDate := now.AddDate(0, 0, 7)
			if s := req.GetString("date_range_start", ""); s != "" {
				if t, err := time.Parse("2006-01-02", s); err == nil {
					startDate = t
				}
			}
			if e := req.GetString("date_range_end", ""); e != "" {
				if t, err := time.Parse("2006-01-02", e); err == nil {
					endDate = t
				}
			}

			bhStart := 9
			bhEnd := 17
			if s := req.GetString("business_hours_start", ""); s != "" {
				fmt.Sscanf(s, "%d", &bhStart)
			}
			if s := req.GetString("business_hours_end", ""); s != "" {
				fmt.Sscanf(s, "%d", &bhEnd)
			}

			// Fetch all events in range
			tr := &TimeRange{
				Start: formatICal(startDate),
				End:   formatICal(endDate),
			}

			propBody := buildPropfindBody("d:displayname", "d:resourcetype")
			pfData, _, _ := nc.doXML("PROPFIND", calendarBasePath(nc)+"/", propBody, map[string]string{"Depth": "1"})

			var busySlots []struct{ start, end time.Time }
			if ms, err := parseMultistatus(pfData); err == nil {
				basePath := calendarBasePath(nc) + "/"
				body := buildCalendarQueryBody("VEVENT", tr)
				for _, r := range ms.Responses {
					if r.Href == basePath {
						continue
					}
					prop := extractPropOK(r)
					if prop == nil || prop.ResourceType.Calendar == nil {
						continue
					}
					cn := strings.TrimSuffix(strings.TrimPrefix(r.Href, basePath), "/")
					calPath := fmt.Sprintf("%s/%s/", calendarBasePath(nc), cn)
					evData, _, _ := nc.doXML("REPORT", calPath, body, map[string]string{"Depth": "1"})
					if evMs, err := parseMultistatus(evData); err == nil {
						for _, er := range evMs.Responses {
							ep := extractPropOK(er)
							if ep == nil || ep.CalendarData == "" {
								continue
							}
							for _, ev := range parseICalEvents(ep.CalendarData) {
								s := parseICalTime(ev["DTSTART"])
								e := parseICalTime(ev["DTEND"])
								if !s.IsZero() && !e.IsZero() {
									busySlots = append(busySlots, struct{ start, end time.Time }{s, e})
								}
							}
						}
					}
				}
			}

			// Find free slots
			var freeSlots []map[string]string
			for d := startDate; d.Before(endDate); d = d.AddDate(0, 0, 1) {
				if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
					continue
				}
				dayStart := time.Date(d.Year(), d.Month(), d.Day(), bhStart, 0, 0, 0, d.Location())
				dayEnd := time.Date(d.Year(), d.Month(), d.Day(), bhEnd, 0, 0, 0, d.Location())
				cursor := dayStart

				for cursor.Add(time.Duration(duration) * time.Minute).Before(dayEnd) || cursor.Add(time.Duration(duration)*time.Minute).Equal(dayEnd) {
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
		},
	)

	// ── nc_calendar_bulk_operations ──
	srv.AddTool(
		mcp.NewTool("nc_calendar_bulk_operations",
			mcp.WithDescription("Bulk update or delete events matching filter criteria"),
			mcp.WithString("operation", mcp.Description("'delete' or 'update'"), mcp.Required()),
			mcp.WithString("calendar_name", mcp.Description("Calendar to operate on"), mcp.Required()),
			mcp.WithString("title_contains", mcp.Description("Filter: title must contain this text")),
			mcp.WithString("categories", mcp.Description("Filter: comma-separated categories")),
			mcp.WithString("start_date", mcp.Description("Filter: events after this date (YYYY-MM-DD)")),
			mcp.WithString("end_date", mcp.Description("Filter: events before this date (YYYY-MM-DD)")),
			mcp.WithString("new_title", mcp.Description("For update: new title")),
			mcp.WithString("new_description", mcp.Description("For update: new description")),
			mcp.WithString("new_location", mcp.Description("For update: new location")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			op := req.GetString("operation", "")
			calName := req.GetString("calendar_name", "")
			titleFilter := strings.ToLower(req.GetString("title_contains", ""))

			var tr *TimeRange
			if s, e := req.GetString("start_date", ""), req.GetString("end_date", ""); s != "" && e != "" {
				tr = &TimeRange{
					Start: strings.ReplaceAll(s, "-", "") + "T000000Z",
					End:   strings.ReplaceAll(e, "-", "") + "T235959Z",
				}
			}

			body := buildCalendarQueryBody("VEVENT", tr)
			calPath := fmt.Sprintf("%s/%s/", calendarBasePath(nc), calName)
			data, _, err := nc.doXML("REPORT", calPath, body, map[string]string{"Depth": "1"})
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			ms, err := parseMultistatus(data)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			affected := 0
			for _, r := range ms.Responses {
				prop := extractPropOK(r)
				if prop == nil || prop.CalendarData == "" {
					continue
				}
				events := parseICalEvents(prop.CalendarData)
				if len(events) == 0 {
					continue
				}
				ev := events[0]

				if titleFilter != "" && !strings.Contains(strings.ToLower(ev["SUMMARY"]), titleFilter) {
					continue
				}

				switch op {
				case "delete":
					nc.doRaw("DELETE", r.Href, nil, nil)
					affected++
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
						updated := updateICalComponent(prop.CalendarData, "VEVENT", updates)
						headers := map[string]string{"Content-Type": "text/calendar; charset=utf-8"}
						nc.doRaw("PUT", r.Href, []byte(updated), headers)
						affected++
					}
				}
			}

			return mcp.NewToolResultText(fmt.Sprintf("Bulk %s: %d events affected", op, affected)), nil
		},
	)
}

func parseICalTime(s string) time.Time {
	for _, layout := range []string{
		"20060102T150405Z",
		"20060102T150405",
		"20060102",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
