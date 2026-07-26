package calendar

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"nextcloud-mcp-go/internal/dav"
)

func (s *service) listTasks(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	body := dav.BuildCalendarQueryBody("VTODO", nil)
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

	statusFilter := strings.ToUpper(req.GetString("status_filter", ""))
	tasks := []map[string]string{}
	for _, r := range ms.Responses {
		prop := dav.ExtractPropOK(r)
		if prop == nil || prop.CalendarData == "" {
			continue
		}
		for _, t := range dav.ParseICalTodos(prop.CalendarData) {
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
}

func (s *service) createTask(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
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
	var vtimezone string
	if v := req.GetString("due", ""); v != "" {
		if dav.IsDateOnly(v) {
			props["DUE;VALUE=DATE"] = dav.FormatICalLocalIn(v, nc.Location())
		} else {
			props[withTZID("DUE", timezoneID(nc))] = dav.FormatICalLocalIn(v, nc.Location())
			vtimezone = dav.BuildVTimezone(nc.Location(), startYear(v, nc.Location()))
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

	ical := dav.WrapCalendarWithTZ(dav.BuildVTodo(props), vtimezone)
	path := fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), req.GetString("calendar_name", ""), uid)
	headers := map[string]string{"Content-Type": "text/calendar; charset=utf-8"}
	_, status, err := nc.DoRaw("PUT", path, []byte(ical), headers)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusCreated && status != http.StatusNoContent && status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d creating task", status)), nil
	}
	return mcp.NewToolResultText(fmt.Sprintf("Task created: %s (UID: %s)", req.GetString("summary", ""), uid)), nil
}

func (s *service) updateTask(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	path := fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), req.GetString("calendar_name", ""), req.GetString("task_uid", ""))
	data, status, err := nc.DoRaw("GET", path, nil, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d fetching task", status)), nil
	}

	updates := map[string]string{}
	dueNeedsTZ := false
	if v := req.GetString("summary", ""); v != "" {
		updates["SUMMARY"] = v
	}
	if v := req.GetString("description", ""); v != "" {
		updates["DESCRIPTION"] = v
	}
	if v := req.GetString("due", ""); v != "" {
		// A date-only DUE must be marked as such; without VALUE=DATE the value
		// is read as a malformed DATE-TIME.
		key := withTZID("DUE", timezoneID(nc))
		if dav.IsDateOnly(v) {
			key = "DUE;VALUE=DATE"
		}
		updates[key] = dav.FormatICalLocalIn(v, nc.Location())
		dueNeedsTZ = !dav.IsDateOnly(v)
	}
	if v := req.GetString("priority", ""); v != "" {
		updates["PRIORITY"] = v
	}
	if v := req.GetString("status", ""); v != "" {
		updates["STATUS"] = v
		if v == "COMPLETED" {
			updates["COMPLETED"] = dav.FormatICal(time.Now())
			updates["PERCENT-COMPLETE"] = "100"
		}
	}
	if v := req.GetString("percent_complete", ""); v != "" {
		updates["PERCENT-COMPLETE"] = v
	}

	updated := dav.UpdateICalComponent(string(data), "VTODO", updates)
	if dueNeedsTZ && timezoneID(nc) != "" {
		updated = dav.EnsureVTimezone(updated, nc.Location(), time.Now().In(nc.Location()).Year())
	}
	headers := map[string]string{"Content-Type": "text/calendar; charset=utf-8"}
	_, status, err = nc.DoRaw("PUT", path, []byte(updated), headers)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusNoContent && status != http.StatusOK && status != http.StatusCreated {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d updating task", status)), nil
	}
	return mcp.NewToolResultText("Task updated"), nil
}

func (s *service) deleteTask(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	path := fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), req.GetString("calendar_name", ""), req.GetString("task_uid", ""))
	_, status, err := nc.DoRaw("DELETE", path, nil, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusNoContent && status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d deleting task", status)), nil
	}
	return mcp.NewToolResultText("Task deleted"), nil
}

func taskTools(s *service, ip mcp.ToolOption) []server.ServerTool {
	return []server.ServerTool{
		// ── nc_tasks_list ──
		{
			Tool: mcp.NewTool("nc_tasks_list",
				mcp.WithDescription("List tasks (VTODO) from a calendar/task list"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("calendar_name", mcp.Description("Calendar/task list name (URL slug from nc_calendar_list)"), mcp.Required()),
				mcp.WithString("status_filter", mcp.Description("Filter by status: NEEDS-ACTION, IN-PROCESS, COMPLETED, CANCELLED")),
				ip,
			),
			Handler: s.listTasks,
		},

		// ── nc_tasks_create ──
		{
			Tool: mcp.NewTool("nc_tasks_create",
				mcp.WithDescription("Create a new task"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("calendar_name", mcp.Description("Calendar/task list name (URL slug from nc_calendar_list)"), mcp.Required()),
				mcp.WithString("summary", mcp.Description("Task summary/title"), mcp.Required()),
				mcp.WithString("description", mcp.Description("Task description")),
				mcp.WithString("due", mcp.Description("Due date (YYYY-MM-DD or ISO datetime)")),
				mcp.WithString("priority", mcp.Description("Priority 1-9 (1=highest, 9=lowest)")),
				mcp.WithString("categories", mcp.Description("Comma-separated categories")),
				mcp.WithString("status", mcp.Description("NEEDS-ACTION, IN-PROCESS, COMPLETED, CANCELLED (default NEEDS-ACTION)")),
				ip,
			),
			Handler: s.createTask,
		},

		// ── nc_tasks_update ──
		{
			Tool: mcp.NewTool("nc_tasks_update",
				mcp.WithDescription("Update an existing task"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("calendar_name", mcp.Description("Calendar/task list name (URL slug from nc_calendar_list)"), mcp.Required()),
				mcp.WithString("task_uid", mcp.Description("Task UID (from nc_tasks_list)"), mcp.Required()),
				mcp.WithString("summary", mcp.Description("New summary")),
				mcp.WithString("description", mcp.Description("New description")),
				mcp.WithString("due", mcp.Description("New due date (YYYY-MM-DD or ISO datetime)")),
				mcp.WithString("priority", mcp.Description("New priority")),
				mcp.WithString("status", mcp.Description("New status (NEEDS-ACTION, IN-PROCESS, COMPLETED, CANCELLED)")),
				mcp.WithString("percent_complete", mcp.Description("Percent complete (0-100)")),
				ip,
			),
			Handler: s.updateTask,
		},

		// ── nc_tasks_delete ──
		{
			Tool: mcp.NewTool("nc_tasks_delete",
				mcp.WithDescription("Delete a task"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("calendar_name", mcp.Description("Calendar/task list name (URL slug from nc_calendar_list)"), mcp.Required()),
				mcp.WithString("task_uid", mcp.Description("Task UID (from nc_tasks_list)"), mcp.Required()),
				ip,
			),
			Handler: s.deleteTask,
		},
	}
}
