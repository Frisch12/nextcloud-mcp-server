package dav

import (
	"strings"
	"testing"
	"time"
)

// ── WrapCalendar ──

func TestWrapCalendar_WrapsComponentInVCalendarEnvelope(t *testing.T) {
	// Arrange
	component := "BEGIN:VEVENT\r\nSUMMARY:Test\r\nEND:VEVENT\r\n"

	// Act
	result := WrapCalendar(component)

	// Assert
	if !strings.HasPrefix(result, "BEGIN:VCALENDAR\r\n") {
		t.Error("expected output to start with BEGIN:VCALENDAR")
	}
	if !strings.HasSuffix(result, "END:VCALENDAR\r\n") {
		t.Error("expected output to end with END:VCALENDAR")
	}
	if !strings.Contains(result, "VERSION:2.0") {
		t.Error("expected VERSION:2.0 in envelope")
	}
	if !strings.Contains(result, "PRODID:-//Nextcloud MCP Go//EN") {
		t.Error("expected PRODID in envelope")
	}
	if !strings.Contains(result, component) {
		t.Error("expected original component preserved inside envelope")
	}
}

func TestWrapCalendar_EmptyComponentStillProducesValidEnvelope(t *testing.T) {
	// Arrange / Act
	result := WrapCalendar("")

	// Assert
	if !strings.Contains(result, "BEGIN:VCALENDAR") {
		t.Error("expected BEGIN:VCALENDAR even for empty component")
	}
	if !strings.Contains(result, "END:VCALENDAR") {
		t.Error("expected END:VCALENDAR even for empty component")
	}
}

// ── BuildVEvent ──

func TestBuildVEvent_ContainsUIDAndDTSTAMP(t *testing.T) {
	// Arrange
	props := map[string]string{
		"SUMMARY": "Team Meeting",
		"DTSTART": "20250115T090000Z",
		"DTEND":   "20250115T100000Z",
	}

	// Act
	result := BuildVEvent(props)

	// Assert
	if !strings.HasPrefix(result, "BEGIN:VEVENT\r\n") {
		t.Error("expected BEGIN:VEVENT header")
	}
	if !strings.HasSuffix(result, "END:VEVENT\r\n") {
		t.Error("expected END:VEVENT footer")
	}
	if !strings.Contains(result, "UID:") {
		t.Error("expected auto-generated UID")
	}
	if !strings.Contains(result, "DTSTAMP:") {
		t.Error("expected DTSTAMP to be present")
	}
	if !strings.Contains(result, "SUMMARY:Team Meeting") {
		t.Error("expected SUMMARY property")
	}
	if !strings.Contains(result, "DTSTART:20250115T090000Z") {
		t.Error("expected DTSTART property")
	}
}

func TestBuildVEvent_UsesProvidedUID(t *testing.T) {
	// Arrange
	props := map[string]string{
		"UID":     "my-fixed-uid-123@example.com",
		"SUMMARY": "Meeting",
	}

	// Act
	result := BuildVEvent(props)

	// Assert
	if !strings.Contains(result, "UID:my-fixed-uid-123@example.com") {
		t.Error("expected explicitly provided UID to be used")
	}
}

func TestBuildVEvent_EmptyValuesAreOmitted(t *testing.T) {
	// Arrange
	props := map[string]string{
		"SUMMARY":     "Present",
		"DESCRIPTION": "",
	}

	// Act
	result := BuildVEvent(props)

	// Assert
	if strings.Contains(result, "DESCRIPTION:") {
		t.Error("expected empty DESCRIPTION property to be omitted")
	}
	if !strings.Contains(result, "SUMMARY:Present") {
		t.Error("expected SUMMARY to be present")
	}
}

// ── BuildVTodo ──

func TestBuildVTodo_ContainsUIDAndDTSTAMP(t *testing.T) {
	// Arrange
	props := map[string]string{
		"SUMMARY": "Write tests",
		"DUE":     "20250201T120000Z",
	}

	// Act
	result := BuildVTodo(props)

	// Assert
	if !strings.HasPrefix(result, "BEGIN:VTODO\r\n") {
		t.Error("expected BEGIN:VTODO header")
	}
	if !strings.HasSuffix(result, "END:VTODO\r\n") {
		t.Error("expected END:VTODO footer")
	}
	if !strings.Contains(result, "UID:") {
		t.Error("expected auto-generated UID")
	}
	if !strings.Contains(result, "DTSTAMP:") {
		t.Error("expected DTSTAMP to be present")
	}
	if !strings.Contains(result, "SUMMARY:Write tests") {
		t.Error("expected SUMMARY property")
	}
}

func TestBuildVTodo_UsesProvidedUID(t *testing.T) {
	// Arrange
	props := map[string]string{
		"UID":     "todo-uid-456@example.com",
		"SUMMARY": "Task",
	}

	// Act
	result := BuildVTodo(props)

	// Assert
	if !strings.Contains(result, "UID:todo-uid-456@example.com") {
		t.Error("expected explicitly provided UID to be used")
	}
}

func TestBuildVTodo_EmptyValuesAreOmitted(t *testing.T) {
	// Arrange
	props := map[string]string{
		"SUMMARY":  "Keep this",
		"LOCATION": "",
	}

	// Act
	result := BuildVTodo(props)

	// Assert
	if strings.Contains(result, "LOCATION:") {
		t.Error("expected empty LOCATION to be omitted")
	}
}

// ── FormatICal ──

func TestFormatICal_FormatsToUTCICalFormat(t *testing.T) {
	// Arrange — use a fixed time to make the test deterministic
	t0 := time.Date(2025, 1, 15, 14, 30, 45, 0, time.UTC)

	// Act
	result := FormatICal(t0)

	// Assert
	if result != "20250115T143045Z" {
		t.Errorf("expected '20250115T143045Z', got %q", result)
	}
}

func TestFormatICal_ConvertsNonUTCToUTC(t *testing.T) {
	// Arrange — UTC+2 means the UTC representation is 2 hours earlier
	loc := time.FixedZone("UTC+2", 2*60*60)
	t0 := time.Date(2025, 6, 1, 10, 0, 0, 0, loc)

	// Act
	result := FormatICal(t0)

	// Assert
	if result != "20250601T080000Z" {
		t.Errorf("expected '20250601T080000Z', got %q", result)
	}
}

// ── FormatICalDate ──

func TestFormatICalDate_FullISODateTime(t *testing.T) {
	// Arrange / Act
	result := FormatICalDate("2025-01-15T14:00:00")

	// Assert
	if result != "20250115T140000Z" {
		t.Errorf("expected '20250115T140000Z', got %q", result)
	}
}

func TestFormatICalDate_ISODateTimeWithoutSeconds(t *testing.T) {
	// Arrange / Act
	result := FormatICalDate("2025-01-15T14:30")

	// Assert
	if result != "20250115T143000Z" {
		t.Errorf("expected '20250115T143000Z', got %q", result)
	}
}

func TestFormatICalDate_DateOnly(t *testing.T) {
	// Arrange / Act
	result := FormatICalDate("2025-01-15")

	// Assert
	if result != "20250115" {
		t.Errorf("expected '20250115', got %q", result)
	}
}

func TestFormatICalDate_UnrecognizedFormatPassthrough(t *testing.T) {
	// Arrange
	input := "20250115T140000Z"

	// Act
	result := FormatICalDate(input)

	// Assert — already in iCal format, should pass through unchanged
	if result != input {
		t.Errorf("expected passthrough of %q, got %q", input, result)
	}
}

// ── IsDateOnly ──

func TestIsDateOnly_ReturnsTrueForDateString(t *testing.T) {
	// Arrange / Act / Assert
	if !IsDateOnly("2025-01-15") {
		t.Error("expected true for date-only string '2025-01-15'")
	}
}

func TestIsDateOnly_ReturnsFalseForDateTimeString(t *testing.T) {
	// Arrange / Act / Assert
	if IsDateOnly("2025-01-15T14:00:00") {
		t.Error("expected false for datetime string '2025-01-15T14:00:00'")
	}
}

func TestIsDateOnly_ReturnsFalseForICalDateTimeFormat(t *testing.T) {
	// Arrange / Act / Assert
	if IsDateOnly("20250115T140000Z") {
		t.Error("expected false for iCal datetime format '20250115T140000Z'")
	}
}

func TestIsDateOnly_ReturnsFalseForArbitraryString(t *testing.T) {
	// Arrange / Act / Assert
	if IsDateOnly("not a date") {
		t.Error("expected false for arbitrary string")
	}
}

// ── ParseICalEvents ──

func TestParseICalEvents_ParsesMultipleEvents(t *testing.T) {
	// Arrange
	ical := "BEGIN:VCALENDAR\r\n" +
		"VERSION:2.0\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:event-1@test\r\n" +
		"SUMMARY:First Event\r\n" +
		"DTSTART:20250115T090000Z\r\n" +
		"DTEND:20250115T100000Z\r\n" +
		"END:VEVENT\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:event-2@test\r\n" +
		"SUMMARY:Second Event\r\n" +
		"DTSTART:20250116T100000Z\r\n" +
		"END:VEVENT\r\n" +
		"END:VCALENDAR\r\n"

	// Act
	events := ParseICalEvents(ical)

	// Assert
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	if events[0]["UID"] != "event-1@test" {
		t.Errorf("expected first event UID 'event-1@test', got %q", events[0]["UID"])
	}
	if events[0]["SUMMARY"] != "First Event" {
		t.Errorf("expected first event SUMMARY 'First Event', got %q", events[0]["SUMMARY"])
	}
	if events[1]["UID"] != "event-2@test" {
		t.Errorf("expected second event UID 'event-2@test', got %q", events[1]["UID"])
	}
}

func TestParseICalEvents_NoEventsReturnsEmptySlice(t *testing.T) {
	// Arrange
	ical := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nEND:VCALENDAR\r\n"

	// Act
	events := ParseICalEvents(ical)

	// Assert
	if len(events) != 0 {
		t.Errorf("expected 0 events, got %d", len(events))
	}
}

func TestParseICalEvents_StripsParamsFromKey(t *testing.T) {
	// Arrange — DTSTART can have a VALUE parameter
	ical := "BEGIN:VEVENT\r\n" +
		"UID:event-with-params@test\r\n" +
		"DTSTART;VALUE=DATE:20250115\r\n" +
		"SUMMARY:All Day\r\n" +
		"END:VEVENT\r\n"

	// Act
	events := ParseICalEvents(ical)

	// Assert
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0]["DTSTART"] != "20250115" {
		t.Errorf("expected DTSTART '20250115' after stripping params, got %q", events[0]["DTSTART"])
	}
}

// ── ParseICalTodos ──

func TestParseICalTodos_ParsesTodoData(t *testing.T) {
	// Arrange
	ical := "BEGIN:VCALENDAR\r\n" +
		"VERSION:2.0\r\n" +
		"BEGIN:VTODO\r\n" +
		"UID:todo-1@test\r\n" +
		"SUMMARY:Write documentation\r\n" +
		"STATUS:NEEDS-ACTION\r\n" +
		"DUE:20250201T120000Z\r\n" +
		"END:VTODO\r\n" +
		"END:VCALENDAR\r\n"

	// Act
	todos := ParseICalTodos(ical)

	// Assert
	if len(todos) != 1 {
		t.Fatalf("expected 1 todo, got %d", len(todos))
	}
	if todos[0]["UID"] != "todo-1@test" {
		t.Errorf("expected UID 'todo-1@test', got %q", todos[0]["UID"])
	}
	if todos[0]["SUMMARY"] != "Write documentation" {
		t.Errorf("expected SUMMARY 'Write documentation', got %q", todos[0]["SUMMARY"])
	}
	if todos[0]["STATUS"] != "NEEDS-ACTION" {
		t.Errorf("expected STATUS 'NEEDS-ACTION', got %q", todos[0]["STATUS"])
	}
}

func TestParseICalTodos_DoesNotReturnVEvents(t *testing.T) {
	// Arrange — data contains both VEVENT and VTODO
	ical := "BEGIN:VCALENDAR\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:event@test\r\n" +
		"SUMMARY:Should not appear\r\n" +
		"END:VEVENT\r\n" +
		"BEGIN:VTODO\r\n" +
		"UID:todo@test\r\n" +
		"SUMMARY:Should appear\r\n" +
		"END:VTODO\r\n" +
		"END:VCALENDAR\r\n"

	// Act
	todos := ParseICalTodos(ical)

	// Assert
	if len(todos) != 1 {
		t.Fatalf("expected 1 todo, got %d", len(todos))
	}
	if todos[0]["UID"] != "todo@test" {
		t.Errorf("expected 'todo@test', got %q", todos[0]["UID"])
	}
}

// ── UpdateICalComponent ──

func TestUpdateICalComponent_ReplacesExistingProperty(t *testing.T) {
	// Arrange
	original := "BEGIN:VCALENDAR\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:uid-1@test\r\n" +
		"SUMMARY:Old Summary\r\n" +
		"DTSTART:20250101T090000Z\r\n" +
		"END:VEVENT\r\n" +
		"END:VCALENDAR\r\n"
	updates := map[string]string{
		"SUMMARY": "New Summary",
	}

	// Act
	result := UpdateICalComponent(original, "VEVENT", updates)

	// Assert
	if !strings.Contains(result, "SUMMARY:New Summary") {
		t.Error("expected new SUMMARY value in result")
	}
	if strings.Contains(result, "SUMMARY:Old Summary") {
		t.Error("expected old SUMMARY value to be removed")
	}
	// UID and DTSTART must be preserved
	if !strings.Contains(result, "UID:uid-1@test") {
		t.Error("expected UID to be preserved")
	}
	if !strings.Contains(result, "DTSTART:20250101T090000Z") {
		t.Error("expected DTSTART to be preserved")
	}
}

func TestUpdateICalComponent_AddsNewProperty(t *testing.T) {
	// Arrange
	original := "BEGIN:VEVENT\r\n" +
		"UID:uid-2@test\r\n" +
		"SUMMARY:Existing Summary\r\n" +
		"END:VEVENT\r\n"
	updates := map[string]string{
		"DESCRIPTION": "A brand new description",
	}

	// Act
	result := UpdateICalComponent(original, "VEVENT", updates)

	// Assert
	if !strings.Contains(result, "DESCRIPTION:A brand new description") {
		t.Error("expected new DESCRIPTION property to be added")
	}
	if !strings.Contains(result, "SUMMARY:Existing Summary") {
		t.Error("expected existing SUMMARY to be preserved")
	}
}

func TestUpdateICalComponent_EmptyUpdateValueRemovesProperty(t *testing.T) {
	// Arrange
	original := "BEGIN:VEVENT\r\n" +
		"UID:uid-3@test\r\n" +
		"SUMMARY:Keep this\r\n" +
		"DESCRIPTION:Remove me\r\n" +
		"END:VEVENT\r\n"
	updates := map[string]string{
		"DESCRIPTION": "",
	}

	// Act
	result := UpdateICalComponent(original, "VEVENT", updates)

	// Assert — empty value means the line is dropped
	if strings.Contains(result, "DESCRIPTION:Remove me") {
		t.Error("expected DESCRIPTION to be removed when update value is empty")
	}
	if !strings.Contains(result, "SUMMARY:Keep this") {
		t.Error("expected SUMMARY to be preserved")
	}
}
