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
	"nextcloud-mcp-go/internal/bulk"
	"nextcloud-mcp-go/internal/dav"
	"nextcloud-mcp-go/internal/nextcloud"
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
			k, val := icalTime(nc, "DUE", v)
			props[k] = val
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

// taskUpdates reads the VTODO properties the caller wants changed. dueNeedsTZ
// reports whether the new DUE carries a TZID that the object has to declare.
func taskUpdates(nc *nextcloud.Client, req mcp.CallToolRequest) (updates map[string]string, dueNeedsTZ bool) {
	updates = map[string]string{}
	if v := req.GetString("summary", ""); v != "" {
		updates["SUMMARY"] = v
	}
	if v := req.GetString("description", ""); v != "" {
		updates["DESCRIPTION"] = v
	}
	if v := req.GetString("due", ""); v != "" {
		// A date-only DUE must be marked as such; without VALUE=DATE the value
		// is read as a malformed DATE-TIME.
		if dav.IsDateOnly(v) {
			updates["DUE;VALUE=DATE"] = dav.FormatICalLocalIn(v, nc.Location())
		} else {
			key, val := icalTime(nc, "DUE", v)
			updates[key] = val
			dueNeedsTZ = timezoneID(nc) != ""
		}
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
	return updates, dueNeedsTZ
}

// taskPath builds the object path of a task. The UID has to be free of path
// separators — it lands in the path of an authenticated request.
func taskPath(nc *nextcloud.Client, calName, uid string) string {
	return fmt.Sprintf("%s/%s/%s.ics", calendarBasePath(nc), calName, uid)
}

// applyTaskUpdate patches a stored VTODO. CalDAV has no partial update, so the
// object is fetched, the properties are replaced, and the whole thing is
// written back.
func applyTaskUpdate(nc *nextcloud.Client, calName, uid string, updates map[string]string, dueNeedsTZ bool) error {
	path := taskPath(nc, calName, uid)
	data, status, err := nc.DoRaw("GET", path, nil, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("HTTP %d fetching task", status)
	}

	updated := dav.UpdateICalComponent(string(data), "VTODO", updates)
	if dueNeedsTZ {
		updated = dav.EnsureVTimezone(updated, nc.Location(), time.Now().In(nc.Location()).Year())
	}
	headers := map[string]string{"Content-Type": "text/calendar; charset=utf-8"}
	_, status, err = nc.DoRaw("PUT", path, []byte(updated), headers)
	if err != nil {
		return err
	}
	if status != http.StatusNoContent && status != http.StatusOK && status != http.StatusCreated {
		return fmt.Errorf("HTTP %d updating task", status)
	}
	return nil
}

func removeTask(nc *nextcloud.Client, calName, uid string) error {
	_, status, err := nc.DoRaw("DELETE", taskPath(nc, calName, uid), nil, nil)
	if err != nil {
		return err
	}
	if status != http.StatusNoContent && status != http.StatusOK {
		return fmt.Errorf("HTTP %d deleting task", status)
	}
	return nil
}

func (s *service) updateTask(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	updates, dueNeedsTZ := taskUpdates(nc, req)
	if err := applyTaskUpdate(nc, req.GetString("calendar_name", ""), req.GetString("task_uid", ""), updates, dueNeedsTZ); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText("Task updated"), nil
}

func (s *service) deleteTask(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if err := removeTask(nc, req.GetString("calendar_name", ""), req.GetString("task_uid", "")); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText("Task deleted"), nil
}

// bulkTasks runs one action over a list of tasks. The update fields are read
// once and applied to every task; each task is still fetched and written back
// individually, because CalDAV has no partial update.
func (s *service) bulkTasks(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	action := req.GetString("action", "")
	if action != "update" && action != "delete" {
		return mcp.NewToolResultError(fmt.Sprintf("unknown action %q, want update or delete", action)), nil
	}
	calName := req.GetString("calendar_name", "")
	if err := bulk.SafeSegment("calendar_name", calName); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	uids, err := bulk.List(req, "task_uids")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	for _, uid := range uids {
		if err := bulk.SafeSegment("task_uid", uid); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
	}

	updates, dueNeedsTZ := taskUpdates(nc, req)
	// Giving every task the same summary is not a useful bulk edit, so the tool
	// does not offer the field — a stray one is dropped here.
	delete(updates, "SUMMARY")
	if action == "update" && len(updates) == 0 {
		return mcp.NewToolResultError("update needs at least one of status, percent_complete, due, priority, description"), nil
	}

	res := &bulk.Result{}
	for _, uid := range uids {
		var err error
		if action == "delete" {
			err = removeTask(nc, calName, uid)
		} else {
			err = applyTaskUpdate(nc, calName, uid, updates, dueNeedsTZ)
		}
		if err != nil {
			res.Fail(uid, err.Error())
			continue
		}
		res.OK(uid)
	}
	return res.Text(action, "tasks"), nil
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

		// ── nc_tasks_bulk ──
		{
			Tool: mcp.NewTool("nc_tasks_bulk",
				mcp.WithDescription("Update or delete many tasks in a single call — the server loops over the UIDs. Best effort: a task that fails does not stop the rest, and the result names the ones that failed"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("action", mcp.Description("What to do with every listed task"), mcp.Required(), mcp.Enum("update", "delete")),
				mcp.WithString("calendar_name", mcp.Description("Calendar/task list name (URL slug from nc_calendar_list)"), mcp.Required()),
				mcp.WithArray("task_uids", mcp.WithStringItems(), mcp.Description("Task UIDs (from nc_tasks_list); a comma-separated string is also accepted. At most 100 per call"), mcp.Required()),
				mcp.WithString("status", mcp.Description("New status for every task (update): NEEDS-ACTION, IN-PROCESS, COMPLETED, CANCELLED. COMPLETED also sets PERCENT-COMPLETE to 100")),
				mcp.WithString("percent_complete", mcp.Description("Percent complete 0-100 (update)")),
				mcp.WithString("due", mcp.Description("New due date, YYYY-MM-DD or ISO datetime (update)")),
				mcp.WithString("priority", mcp.Description("New priority 1-9 (update)")),
				mcp.WithString("description", mcp.Description("New description (update)")),
				ip,
			),
			Handler: s.bulkTasks,
		},
	}
}
