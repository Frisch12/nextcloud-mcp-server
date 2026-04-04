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

func registerTasksTools(srv *server.MCPServer, reg *Registry) {
	ip := mcp.WithString("instance", mcp.Description("Nextcloud instance name (optional, uses default if omitted)"))

	// ── nc_tasks_list ──
	srv.AddTool(
		mcp.NewTool("nc_tasks_list",
			mcp.WithDescription("List tasks (VTODO) from a calendar/task list"),
			mcp.WithString("calendar_name", mcp.Description("Calendar/task list name"), mcp.Required()),
			mcp.WithString("status_filter", mcp.Description("Filter by status: NEEDS-ACTION, IN-PROCESS, COMPLETED, CANCELLED")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			body := buildCalendarQueryBody("VTODO", nil)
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

			statusFilter := strings.ToUpper(req.GetString("status_filter", ""))
			var tasks []map[string]string
			for _, r := range ms.Responses {
				prop := extractPropOK(r)
				if prop == nil || prop.CalendarData == "" {
					continue
				}
				for _, t := range parseICalTodos(prop.CalendarData) {
					if statusFilter != "" && t["STATUS"] != statusFilter {
						continue
					}
					t["href"] = r.Href
					t["etag"] = prop.Etag
					tasks = append(tasks, t)
				}
			}

			out, _ := json.MarshalIndent(tasks, "", "  ")
			return mcp.NewToolResultText(string(out)), nil
		},
	)

	// ── nc_tasks_create ──
	srv.AddTool(
		mcp.NewTool("nc_tasks_create",
			mcp.WithDescription("Create a new task"),
			mcp.WithString("calendar_name", mcp.Description("Calendar/task list name"), mcp.Required()),
			mcp.WithString("summary", mcp.Description("Task summary/title"), mcp.Required()),
			mcp.WithString("description", mcp.Description("Task description")),
			mcp.WithString("due", mcp.Description("Due date (YYYY-MM-DD or ISO datetime)")),
			mcp.WithString("priority", mcp.Description("Priority 1-9 (1=highest, 9=lowest)")),
			mcp.WithString("categories", mcp.Description("Comma-separated categories")),
			mcp.WithString("status", mcp.Description("NEEDS-ACTION, IN-PROCESS, COMPLETED, CANCELLED (default NEEDS-ACTION)")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			uid := fmt.Sprintf("%d-task@nextcloud-mcp", time.Now().UnixNano())
			props := map[string]string{
				"UID":     uid,
				"SUMMARY": req.GetString("summary", ""),
				"STATUS":  "NEEDS-ACTION",
			}
			if v := req.GetString("description", ""); v != "" {
				props["DESCRIPTION"] = v
			}
			if v := req.GetString("due", ""); v != "" {
				if isDateOnly(v) {
					props["DUE;VALUE=DATE"] = formatICalDate(v)
				} else {
					props["DUE"] = formatICalDate(v)
				}
			}
			if v := req.GetString("priority", ""); v != "" {
				props["PRIORITY"] = v
			}
			if v := req.GetString("categories", ""); v != "" {
				props["CATEGORIES"] = v
			}
			if v := req.GetString("status", ""); v != "" {
				props["STATUS"] = v
			}

			ical := wrapCalendar(buildVTodo(props))
			path := fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), req.GetString("calendar_name", ""), uid)
			headers := map[string]string{"Content-Type": "text/calendar; charset=utf-8"}
			_, status, err := nc.doRaw("PUT", path, []byte(ical), headers)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusCreated && status != http.StatusNoContent && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d creating task", status)), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Task created: %s (UID: %s)", req.GetString("summary", ""), uid)), nil
		},
	)

	// ── nc_tasks_update ──
	srv.AddTool(
		mcp.NewTool("nc_tasks_update",
			mcp.WithDescription("Update an existing task"),
			mcp.WithString("calendar_name", mcp.Description("Calendar/task list name"), mcp.Required()),
			mcp.WithString("task_uid", mcp.Description("Task UID"), mcp.Required()),
			mcp.WithString("summary", mcp.Description("New summary")),
			mcp.WithString("description", mcp.Description("New description")),
			mcp.WithString("due", mcp.Description("New due date")),
			mcp.WithString("priority", mcp.Description("New priority")),
			mcp.WithString("status", mcp.Description("New status (NEEDS-ACTION, IN-PROCESS, COMPLETED, CANCELLED)")),
			mcp.WithString("percent_complete", mcp.Description("Percent complete (0-100)")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			path := fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), req.GetString("calendar_name", ""), req.GetString("task_uid", ""))
			data, status, err := nc.doRaw("GET", path, nil, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d fetching task", status)), nil
			}

			updates := map[string]string{}
			if v := req.GetString("summary", ""); v != "" {
				updates["SUMMARY"] = v
			}
			if v := req.GetString("description", ""); v != "" {
				updates["DESCRIPTION"] = v
			}
			if v := req.GetString("due", ""); v != "" {
				updates["DUE"] = formatICalDate(v)
			}
			if v := req.GetString("priority", ""); v != "" {
				updates["PRIORITY"] = v
			}
			if v := req.GetString("status", ""); v != "" {
				updates["STATUS"] = v
				if v == "COMPLETED" {
					updates["COMPLETED"] = formatICal(time.Now())
					updates["PERCENT-COMPLETE"] = "100"
				}
			}
			if v := req.GetString("percent_complete", ""); v != "" {
				updates["PERCENT-COMPLETE"] = v
			}

			updated := updateICalComponent(string(data), "VTODO", updates)
			headers := map[string]string{"Content-Type": "text/calendar; charset=utf-8"}
			_, status, err = nc.doRaw("PUT", path, []byte(updated), headers)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusNoContent && status != http.StatusOK && status != http.StatusCreated {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d updating task", status)), nil
			}
			return mcp.NewToolResultText("Task updated"), nil
		},
	)

	// ── nc_tasks_delete ──
	srv.AddTool(
		mcp.NewTool("nc_tasks_delete",
			mcp.WithDescription("Delete a task"),
			mcp.WithString("calendar_name", mcp.Description("Calendar/task list name"), mcp.Required()),
			mcp.WithString("task_uid", mcp.Description("Task UID"), mcp.Required()),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			path := fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), req.GetString("calendar_name", ""), req.GetString("task_uid", ""))
			_, status, err := nc.doRaw("DELETE", path, nil, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusNoContent && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d deleting task", status)), nil
			}
			return mcp.NewToolResultText("Task deleted"), nil
		},
	)
}
