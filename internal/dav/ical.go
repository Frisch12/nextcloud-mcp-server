package dav

import (
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"
)

// ── iCalendar Builder ──

func WrapCalendar(component string) string {
	return WrapCalendarWithTZ(component, "")
}

// WrapCalendarWithTZ wraps a component and prepends the VTIMEZONE definition
// that the component's TZID references. Without it a TZID-qualified DTSTART is
// not self-describing, and strict clients fall back to guessing.
func WrapCalendarWithTZ(component, vtimezone string) string {
	return fmt.Sprintf("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Nextcloud MCP Go//EN\r\n%s%sEND:VCALENDAR\r\n",
		vtimezone, component)
}

// BuildVTimezone renders a VTIMEZONE component for loc, deriving the standard
// and daylight transitions from Go's zone database for the given year and
// expressing them as yearly recurrence rules. Returns "" for UTC, for zones
// without a usable transition, or when loc is nil.
func BuildVTimezone(loc *time.Location, year int) string {
	if loc == nil || loc == time.UTC || loc.String() == "UTC" {
		return ""
	}

	transitions := zoneTransitions(loc, year)

	var sb strings.Builder
	sb.WriteString("BEGIN:VTIMEZONE\r\n")
	fmt.Fprintf(&sb, "TZID:%s\r\n", loc.String())

	if len(transitions) == 0 {
		// A zone with a fixed offset still needs one STANDARD block.
		_, offset := time.Date(year, 1, 1, 0, 0, 0, 0, loc).Zone()
		sb.WriteString("BEGIN:STANDARD\r\n")
		fmt.Fprintf(&sb, "DTSTART:%04d0101T000000\r\n", year)
		fmt.Fprintf(&sb, "TZOFFSETFROM:%s\r\n", formatUTCOffset(offset))
		fmt.Fprintf(&sb, "TZOFFSETTO:%s\r\n", formatUTCOffset(offset))
		sb.WriteString("END:STANDARD\r\n")
		sb.WriteString("END:VTIMEZONE\r\n")
		return sb.String()
	}

	for _, tr := range transitions {
		kind := "STANDARD"
		if tr.toDST {
			kind = "DAYLIGHT"
		}
		fmt.Fprintf(&sb, "BEGIN:%s\r\n", kind)
		// DTSTART is the wall-clock onset expressed in the *previous* offset.
		fmt.Fprintf(&sb, "DTSTART:%s\r\n", tr.onset.Format("20060102T150405"))
		fmt.Fprintf(&sb, "TZOFFSETFROM:%s\r\n", formatUTCOffset(tr.offsetFrom))
		fmt.Fprintf(&sb, "TZOFFSETTO:%s\r\n", formatUTCOffset(tr.offsetTo))
		fmt.Fprintf(&sb, "RRULE:FREQ=YEARLY;BYMONTH=%d;BYDAY=%s\r\n", int(tr.onset.Month()), byDayRule(tr.onset))
		fmt.Fprintf(&sb, "END:%s\r\n", kind)
	}
	sb.WriteString("END:VTIMEZONE\r\n")
	return sb.String()
}

type zoneTransition struct {
	onset      time.Time // wall clock before the switch
	offsetFrom int
	offsetTo   int
	toDST      bool
}

// zoneTransitions locates the offset changes of a year by scanning day by day
// and then narrowing down to the exact hour.
func zoneTransitions(loc *time.Location, year int) []zoneTransition {
	var out []zoneTransition
	cursor := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	yearEnd := time.Date(year+1, 1, 1, 0, 0, 0, 0, time.UTC)

	_, prevOffset := cursor.In(loc).Zone()

	for d := cursor.AddDate(0, 0, 1); d.Before(yearEnd); d = d.AddDate(0, 0, 1) {
		_, offset := d.In(loc).Zone()
		if offset == prevOffset {
			continue
		}
		// Narrow the change down to the hour it happened in.
		switchAt := d
		for h := d.Add(-24 * time.Hour); h.Before(d); h = h.Add(time.Hour) {
			if _, o := h.In(loc).Zone(); o != prevOffset {
				switchAt = h
				break
			}
		}
		out = append(out, zoneTransition{
			onset:      switchAt.Add(time.Duration(prevOffset) * time.Second).UTC(),
			offsetFrom: prevOffset,
			offsetTo:   offset,
			toDST:      switchAt.In(loc).IsDST(),
		})
		prevOffset = offset
	}
	return out
}

func formatUTCOffset(seconds int) string {
	sign := "+"
	if seconds < 0 {
		sign = "-"
		seconds = -seconds
	}
	return fmt.Sprintf("%s%02d%02d", sign, seconds/3600, (seconds%3600)/60)
}

// byDayRule expresses a date as an iCalendar BYDAY value, e.g. "-1SU" for the
// last Sunday of the month or "2SU" for the second one.
func byDayRule(t time.Time) string {
	weekdays := [...]string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}
	day := weekdays[int(t.Weekday())]

	lastOfMonth := time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, t.Location()).AddDate(0, 0, -1)
	if t.Day()+7 > lastOfMonth.Day() {
		return "-1" + day
	}
	return fmt.Sprintf("%d%s", (t.Day()-1)/7+1, day)
}

// EnsureVTimezone inserts the VTIMEZONE definition for loc into an existing
// calendar object unless that very zone is already defined. Needed when an
// update rewrites a timestamp to a TZID-qualified value in an object that
// previously stored plain UTC — or a different zone: an event created elsewhere
// carries its own VTIMEZONE, and settling for "some VTIMEZONE exists" would
// leave the rewritten DTSTART pointing at a TZID nothing defines.
func EnsureVTimezone(icalData string, loc *time.Location, year int) string {
	if loc == nil || loc == time.UTC {
		return icalData
	}
	if strings.Contains(icalData, "TZID:"+loc.String()) {
		return icalData
	}
	block := BuildVTimezone(loc, year)
	if block == "" {
		return icalData
	}

	lines := unfoldICalLines(icalData)
	var out []string
	inserted := false
	for _, line := range lines {
		// Insert ahead of the first component that follows the calendar header.
		if !inserted && strings.HasPrefix(line, "BEGIN:") && line != "BEGIN:VCALENDAR" {
			out = append(out, strings.Split(strings.TrimRight(block, "\r\n"), "\r\n")...)
			inserted = true
		}
		out = append(out, line)
	}
	return strings.Join(out, "\r\n") + "\r\n"
}

// ParseICalDuration reads an RFC 5545 DURATION value such as "PT1H30M",
// "P2DT3H" or "-P1D". Weeks (P2W) are exclusive of the other parts, per the
// grammar. Returns false for anything it cannot make sense of, so callers can
// fall back rather than silently treat a bad value as zero.
func ParseICalDuration(s string) (time.Duration, bool) {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if s == "" {
		return 0, false
	}

	negative := false
	switch s[0] {
	case '-':
		negative = true
		s = s[1:]
	case '+':
		s = s[1:]
	}
	if !strings.HasPrefix(s, "P") {
		return 0, false
	}
	s = s[1:]

	units := map[byte]time.Duration{
		'W': 7 * 24 * time.Hour,
		'D': 24 * time.Hour,
		'H': time.Hour,
		'M': time.Minute,
		'S': time.Second,
	}

	var total time.Duration
	var digits string
	seenTime, seenAny, seenAfterTime := false, false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == 'T' {
			seenTime = true
			continue
		}
		if c >= '0' && c <= '9' {
			digits += string(c)
			continue
		}
		unit, ok := units[c]
		if !ok || digits == "" {
			return 0, false
		}
		// M is minutes after the T separator; before it, only W and D are legal
		// — a month is not a fixed duration and has no place here.
		if c == 'M' && !seenTime {
			return 0, false
		}
		if (c == 'H' || c == 'S') && !seenTime {
			return 0, false
		}
		n, err := strconv.Atoi(digits)
		if err != nil {
			return 0, false
		}
		total += time.Duration(n) * unit
		digits = ""
		seenAny = true
		seenAfterTime = seenAfterTime || seenTime
	}
	// A trailing T with nothing behind it, or leftover digits without a unit,
	// is not a duration the grammar allows.
	if digits != "" || !seenAny || (seenTime && !seenAfterTime) {
		return 0, false
	}
	if negative {
		total = -total
	}
	return total, true
}

// FormatICalLocalIn renders a datetime as a TZID-qualified local value (no
// trailing Z). Date-only input is returned unchanged as a DATE value.
func FormatICalLocalIn(s string, loc *time.Location) string {
	if t, ok := ParseNaiveTime(s, loc); ok {
		return t.In(loc).Format("20060102T150405")
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.Format("20060102")
	}
	return s
}

func BuildVEvent(props map[string]string) string {
	uid := props["UID"]
	if uid == "" {
		uid = fmt.Sprintf("%d-%s@nextcloud-mcp", time.Now().UnixNano(), "event")
	}

	var sb strings.Builder
	sb.WriteString("BEGIN:VEVENT\r\n")
	fmt.Fprintf(&sb, "UID:%s\r\n", uid)
	fmt.Fprintf(&sb, "DTSTAMP:%s\r\n", FormatICal(time.Now()))

	for k, v := range props {
		if v == "" || k == "UID" {
			continue
		}
		fmt.Fprintf(&sb, "%s:%s\r\n", k, v)
	}

	sb.WriteString("END:VEVENT\r\n")
	return sb.String()
}

func BuildVTodo(props map[string]string) string {
	uid := props["UID"]
	if uid == "" {
		uid = fmt.Sprintf("%d-%s@nextcloud-mcp", time.Now().UnixNano(), "todo")
	}

	var sb strings.Builder
	sb.WriteString("BEGIN:VTODO\r\n")
	fmt.Fprintf(&sb, "UID:%s\r\n", uid)
	fmt.Fprintf(&sb, "DTSTAMP:%s\r\n", FormatICal(time.Now()))

	for k, v := range props {
		if v == "" || k == "UID" {
			continue
		}
		fmt.Fprintf(&sb, "%s:%s\r\n", k, v)
	}

	sb.WriteString("END:VTODO\r\n")
	return sb.String()
}

func FormatICal(t time.Time) string {
	return t.UTC().Format("20060102T150405Z")
}

var naiveDatetimeLayouts = []string{
	"2006-01-02T15:04:05",
	"2006-01-02T15:04",
	"2006-01-02 15:04:05",
	"2006-01-02 15:04",
}

// ParseNaiveTime interprets a datetime without zone designator in loc. Values
// that already carry an offset or a trailing Z are honoured as given.
func ParseNaiveTime(s string, loc *time.Location) (time.Time, bool) {
	if loc == nil {
		loc = time.UTC
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05Z"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	for _, layout := range naiveDatetimeLayouts {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// FormatICalDateIn converts a tool argument into an iCalendar value. Naive
// datetimes are read as wall-clock time in loc and emitted as UTC, so an event
// requested for 10:00 shows up at 10:00 in that zone. Date-only values stay
// date-only and carry no zone at all.
func FormatICalDateIn(s string, loc *time.Location) string {
	if t, ok := ParseNaiveTime(s, loc); ok {
		return FormatICal(t)
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.Format("20060102")
	}
	return s
}

// FormatICalDate keeps the previous UTC-only behaviour for callers without an
// instance context.
func FormatICalDate(s string) string {
	return FormatICalDateIn(s, time.UTC)
}

func IsDateOnly(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// IsICalDateOnly reports whether a parsed iCalendar value is a DATE rather than
// a DATE-TIME, i.e. "20260726" instead of "20260726T100000".
func IsICalDateOnly(s string) bool {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	_, err := time.Parse("20060102", strings.TrimSpace(s))
	return err == nil
}

// ── iCalendar Parser ──

func ParseICalComponents(data string, compType string) []map[string]string {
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
			key, params, val := parseICalLine(line)
			if key == "" {
				continue
			}
			// Properties may legitimately repeat (ATTENDEE, EXDATE, RDATE,
			// CATEGORIES). Collect them instead of letting the last one win.
			if existing, ok := current[key]; ok {
				current[key] = existing + "\n" + val
			} else {
				current[key] = val
			}
			if tzid := paramValue(params, "TZID"); tzid != "" {
				current[key+"_TZID"] = tzid
			}
		}
	}
	return components
}

func ParseICalEvents(data string) []map[string]string {
	return ParseICalComponents(data, "VEVENT")
}

func ParseICalTodos(data string) []map[string]string {
	return ParseICalComponents(data, "VTODO")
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

// parseICalLine splits a content line into property name, raw parameter list
// and value. Per RFC 5545 a parameter value may be quoted and then contain a
// colon (EMAIL="circle+x@host":mailto:y), so the value separator is the first
// colon outside of quotes — not simply the first colon.
func parseICalLine(line string) (name, params, value string) {
	sep := -1
	inQuotes := false
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '"':
			inQuotes = !inQuotes
		case ':':
			if !inQuotes {
				sep = i
			}
		}
		if sep >= 0 {
			break
		}
	}
	if sep < 0 {
		return "", "", ""
	}

	keyPart := line[:sep]
	value = strings.TrimSpace(line[sep+1:])

	if before, rest, hasSemi := strings.Cut(keyPart, ";"); hasSemi {
		keyPart, params = before, rest
	}
	return strings.TrimSpace(keyPart), params, value
}

// paramValue extracts a single parameter (e.g. TZID) from a raw parameter list,
// respecting quoting of the parameter values.
func paramValue(params, wanted string) string {
	inQuotes := false
	start := 0
	for i := 0; i <= len(params); i++ {
		if i < len(params) {
			if params[i] == '"' {
				inQuotes = !inQuotes
			}
			if params[i] != ';' || inQuotes {
				continue
			}
		}
		if name, val, ok := strings.Cut(params[start:i], "="); ok {
			if strings.EqualFold(strings.TrimSpace(name), wanted) {
				return strings.Trim(strings.TrimSpace(val), `"`)
			}
		}
		start = i + 1
	}
	return ""
}

// UpdateICalComponent replaces properties in an existing iCal component.
// Update keys may carry parameters ("DUE;VALUE=DATE"); matching against the
// existing content line then uses the property name only, while the written
// line keeps the parameters. DTSTAMP is always refreshed — RFC 5545 defines it
// as the time the instance was last revised, and stale values confuse syncing
// clients.
func UpdateICalComponent(icalData string, compType string, updates map[string]string) string {
	lines := unfoldICalLines(icalData)
	var result []string
	inComponent := false
	updatedKeys := make(map[string]bool)

	updates = maps.Clone(updates)
	if updates == nil {
		updates = map[string]string{}
	}
	updates["DTSTAMP"] = FormatICal(time.Now())

	// Index the updates by bare property name so a line with parameters still
	// matches the update that carries them.
	byName := make(map[string]string, len(updates))
	for k := range updates {
		name, _, _ := strings.Cut(k, ";")
		byName[name] = k
	}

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
			name, _, _ := parseICalLine(line)
			if updateKey, ok := byName[name]; ok {
				if newVal := updates[updateKey]; newVal != "" {
					result = append(result, fmt.Sprintf("%s:%s", updateKey, newVal))
				}
				updatedKeys[updateKey] = true
				continue
			}
		}
		result = append(result, line)
	}
	return strings.Join(result, "\r\n") + "\r\n"
}
