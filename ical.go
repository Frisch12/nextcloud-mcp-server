package main

import (
	"fmt"
	"strings"
	"time"
)

// ── iCalendar Builder ──

func wrapCalendar(component string) string {
	return fmt.Sprintf("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Nextcloud MCP Go//EN\r\n%sEND:VCALENDAR\r\n", component)
}

func buildVEvent(props map[string]string) string {
	uid := props["UID"]
	if uid == "" {
		uid = fmt.Sprintf("%d-%s@nextcloud-mcp", time.Now().UnixNano(), "event")
	}

	var sb strings.Builder
	sb.WriteString("BEGIN:VEVENT\r\n")
	sb.WriteString(fmt.Sprintf("UID:%s\r\n", uid))
	sb.WriteString(fmt.Sprintf("DTSTAMP:%s\r\n", formatICal(time.Now())))

	for k, v := range props {
		if v == "" || k == "UID" {
			continue
		}
		sb.WriteString(fmt.Sprintf("%s:%s\r\n", k, v))
	}

	sb.WriteString("END:VEVENT\r\n")
	return sb.String()
}

func buildVTodo(props map[string]string) string {
	uid := props["UID"]
	if uid == "" {
		uid = fmt.Sprintf("%d-%s@nextcloud-mcp", time.Now().UnixNano(), "todo")
	}

	var sb strings.Builder
	sb.WriteString("BEGIN:VTODO\r\n")
	sb.WriteString(fmt.Sprintf("UID:%s\r\n", uid))
	sb.WriteString(fmt.Sprintf("DTSTAMP:%s\r\n", formatICal(time.Now())))

	for k, v := range props {
		if v == "" || k == "UID" {
			continue
		}
		sb.WriteString(fmt.Sprintf("%s:%s\r\n", k, v))
	}

	sb.WriteString("END:VTODO\r\n")
	return sb.String()
}

func formatICal(t time.Time) string {
	return t.UTC().Format("20060102T150405Z")
}

func formatICalDate(s string) string {
	// Try ISO format first (2025-01-15T14:00:00)
	for _, layout := range []string{
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return formatICal(t)
		}
	}
	// Try date-only (2025-01-15)
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.Format("20060102")
	}
	return s
}

func isDateOnly(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// ── iCalendar Parser ──

func parseICalComponents(data string, compType string) []map[string]string {
	var components []map[string]string
	lines := unfoldICalLines(data)
	var current map[string]string
	inComponent := false

	beginTag := "BEGIN:" + compType
	endTag := "END:" + compType

	for _, line := range lines {
		if line == beginTag {
			current = make(map[string]string)
			inComponent = true
			continue
		}
		if line == endTag && inComponent {
			components = append(components, current)
			inComponent = false
			continue
		}
		if inComponent && current != nil {
			key, val := parseICalLine(line)
			if key != "" {
				current[key] = val
			}
		}
	}
	return components
}

func parseICalEvents(data string) []map[string]string {
	return parseICalComponents(data, "VEVENT")
}

func parseICalTodos(data string) []map[string]string {
	return parseICalComponents(data, "VTODO")
}

func unfoldICalLines(data string) []string {
	// iCal line unfolding: lines starting with space/tab are continuations
	data = strings.ReplaceAll(data, "\r\n", "\n")
	raw := strings.Split(data, "\n")
	var lines []string
	for _, r := range raw {
		if len(r) > 0 && (r[0] == ' ' || r[0] == '\t') && len(lines) > 0 {
			lines[len(lines)-1] += r[1:]
		} else {
			lines = append(lines, r)
		}
	}
	return lines
}

func parseICalLine(line string) (string, string) {
	// Format: PROPERTY;PARAMS:VALUE or PROPERTY:VALUE
	idx := strings.Index(line, ":")
	if idx < 0 {
		return "", ""
	}
	keyPart := line[:idx]
	value := line[idx+1:]

	// Strip parameters (e.g., DTSTART;VALUE=DATE -> DTSTART)
	if semi := strings.Index(keyPart, ";"); semi >= 0 {
		keyPart = keyPart[:semi]
	}

	return strings.TrimSpace(keyPart), strings.TrimSpace(value)
}

// updateICalComponent replaces properties in an existing iCal component.
func updateICalComponent(icalData string, compType string, updates map[string]string) string {
	lines := unfoldICalLines(icalData)
	var result []string
	inComponent := false
	updatedKeys := make(map[string]bool)

	beginTag := "BEGIN:" + compType
	endTag := "END:" + compType

	for _, line := range lines {
		if line == beginTag {
			inComponent = true
			result = append(result, line)
			continue
		}
		if line == endTag && inComponent {
			// Add any new properties that weren't already present
			for k, v := range updates {
				if !updatedKeys[k] && v != "" {
					result = append(result, fmt.Sprintf("%s:%s", k, v))
				}
			}
			result = append(result, line)
			inComponent = false
			continue
		}
		if inComponent {
			key, _ := parseICalLine(line)
			if newVal, ok := updates[key]; ok {
				if newVal != "" {
					result = append(result, fmt.Sprintf("%s:%s", key, newVal))
				}
				updatedKeys[key] = true
				continue
			}
		}
		result = append(result, line)
	}
	return strings.Join(result, "\r\n") + "\r\n"
}
