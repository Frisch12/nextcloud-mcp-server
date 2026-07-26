package dav

import (
	"strings"
	"testing"
)

// ── BuildPropfindBody ──

func TestBuildPropfindBody_WithProps(t *testing.T) {
	// Arrange
	props := []string{"d:displayname", "d:getetag", "cal:calendar-data"}

	// Act
	result := BuildPropfindBody(props...)

	// Assert
	if !strings.Contains(result, `<?xml version="1.0" encoding="utf-8"?>`) {
		t.Error("expected XML declaration")
	}
	if !strings.Contains(result, `<d:propfind`) {
		t.Error("expected propfind root element")
	}
	if !strings.Contains(result, `<d:displayname/>`) {
		t.Error("expected d:displayname prop")
	}
	if !strings.Contains(result, `<d:getetag/>`) {
		t.Error("expected d:getetag prop")
	}
	if !strings.Contains(result, `<cal:calendar-data/>`) {
		t.Error("expected cal:calendar-data prop")
	}
	if !strings.Contains(result, `xmlns:d="DAV:"`) {
		t.Error("expected DAV namespace declaration")
	}
}

func TestBuildPropfindBody_NoProps(t *testing.T) {
	// Arrange / Act
	result := BuildPropfindBody()

	// Assert
	if !strings.Contains(result, `<d:prop></d:prop>`) {
		t.Errorf("expected empty d:prop element, got: %s", result)
	}
}

// ── BuildCalendarQueryBody ──

func TestBuildCalendarQueryBody_WithTimeRange(t *testing.T) {
	// Arrange
	tr := &TimeRange{Start: "20250101T000000Z", End: "20250201T000000Z"}

	// Act
	result := BuildCalendarQueryBody("VEVENT", tr)

	// Assert
	if !strings.Contains(result, `<cal:comp-filter name="VEVENT">`) {
		t.Error("expected VEVENT comp-filter")
	}
	if !strings.Contains(result, `<cal:time-range start="20250101T000000Z" end="20250201T000000Z"/>`) {
		t.Error("expected time-range element with correct attributes")
	}
	if !strings.Contains(result, `<d:getetag/>`) {
		t.Error("expected getetag in prop selection")
	}
	if !strings.Contains(result, `<cal:calendar-data>`) {
		t.Error("expected calendar-data in prop selection")
	}
	if !strings.Contains(result, `<cal:expand start="20250101T000000Z" end="20250201T000000Z"/>`) {
		t.Error("expected server-side recurrence expansion over the queried window")
	}
}

func TestBuildCalendarQueryBody_WithoutTimeRange(t *testing.T) {
	// Arrange / Act
	result := BuildCalendarQueryBody("VTODO", nil)

	// Assert
	if !strings.Contains(result, `<cal:comp-filter name="VTODO">`) {
		t.Error("expected VTODO comp-filter")
	}
	if strings.Contains(result, "cal:time-range") {
		t.Error("expected no time-range element when TimeRange is nil")
	}
	// The VTODO filter should have an empty body
	if !strings.Contains(result, `<cal:comp-filter name="VTODO"></cal:comp-filter>`) {
		t.Errorf("expected empty VTODO comp-filter, got: %s", result)
	}
}

// ── BuildMkcalendarBody ──

func TestBuildMkcalendarBody_AllFields(t *testing.T) {
	// Arrange / Act
	result := BuildMkcalendarBody("My Calendar", "A test calendar", "#FF0000")

	// Assert
	if !strings.Contains(result, `<d:displayname>My Calendar</d:displayname>`) {
		t.Error("expected displayname element")
	}
	if !strings.Contains(result, `<cal:calendar-description>A test calendar</cal:calendar-description>`) {
		t.Error("expected calendar-description element")
	}
	if !strings.Contains(result, `#FF0000`) {
		t.Error("expected color value")
	}
	if !strings.Contains(result, `<cal:mkcalendar`) {
		t.Error("expected mkcalendar root element")
	}
}

func TestBuildMkcalendarBody_EmptyFields(t *testing.T) {
	// Arrange / Act
	result := BuildMkcalendarBody("", "", "")

	// Assert — no optional elements should be emitted
	if strings.Contains(result, "displayname") {
		t.Error("expected no displayname element when empty")
	}
	if strings.Contains(result, "calendar-description") {
		t.Error("expected no calendar-description element when empty")
	}
	if strings.Contains(result, "calendar-color") {
		t.Error("expected no calendar-color element when empty")
	}
}

func TestBuildMkcalendarBody_XmlEscapesSpecialChars(t *testing.T) {
	// Arrange / Act
	result := BuildMkcalendarBody("A & B <Calendar>", "", "")

	// Assert
	if strings.Contains(result, "A & B") {
		t.Error("expected & to be XML-escaped")
	}
	if !strings.Contains(result, "A &amp; B") {
		t.Error("expected &amp; in output")
	}
}

// ── BuildSearchBody ──

func TestBuildSearchBody_WithLimit(t *testing.T) {
	// Arrange / Act
	result := BuildSearchBody("/dav/files/user", "<d:like/>", 25)

	// Assert
	if !strings.Contains(result, `<d:href>/dav/files/user</d:href>`) {
		t.Error("expected scope href")
	}
	if !strings.Contains(result, `<d:nresults>25</d:nresults>`) {
		t.Error("expected nresults element with value 25")
	}
	if !strings.Contains(result, `<d:where><d:like/></d:where>`) {
		t.Error("expected conditions inside where element")
	}
}

func TestBuildSearchBody_WithoutLimit(t *testing.T) {
	// Arrange / Act
	result := BuildSearchBody("/dav/files/user", "<d:eq/>", 0)

	// Assert
	if strings.Contains(result, "d:limit") {
		t.Error("expected no limit element when limit is 0")
	}
	if !strings.Contains(result, `<d:where><d:eq/></d:where>`) {
		t.Error("expected conditions inside where element")
	}
}

// ── BuildSearchNameCondition ──

func TestBuildSearchNameCondition_PlainPattern(t *testing.T) {
	// Arrange / Act
	result := BuildSearchNameCondition("%report%")

	// Assert
	if !strings.Contains(result, `<d:like>`) {
		t.Error("expected like element")
	}
	if !strings.Contains(result, `<d:displayname/>`) {
		t.Error("expected displayname prop")
	}
	if !strings.Contains(result, `<d:literal>%report%</d:literal>`) {
		t.Error("expected literal with pattern")
	}
}

func TestBuildSearchNameCondition_SpecialCharsEscaped(t *testing.T) {
	// Arrange / Act
	result := BuildSearchNameCondition("a & b")

	// Assert
	if strings.Contains(result, "a & b") {
		t.Error("expected & to be XML-escaped")
	}
	if !strings.Contains(result, "a &amp; b") {
		t.Error("expected &amp; in literal")
	}
}

// ── BuildSearchMimeCondition ──

func TestBuildSearchMimeCondition(t *testing.T) {
	// Arrange / Act
	result := BuildSearchMimeCondition("image/%")

	// Assert
	if !strings.Contains(result, `<d:like>`) {
		t.Error("expected like element")
	}
	if !strings.Contains(result, `<d:getcontenttype/>`) {
		t.Error("expected getcontenttype prop")
	}
	if !strings.Contains(result, `<d:literal>image/%</d:literal>`) {
		t.Error("expected literal with mime type")
	}
}

func TestBuildSearchMimeCondition_SpecialCharsEscaped(t *testing.T) {
	// Arrange / Act
	result := BuildSearchMimeCondition("text/plain+xml")

	// Assert
	if !strings.Contains(result, "text/plain+xml") {
		t.Error("expected mime type in output")
	}
}

// ── BuildSearchFavoriteCondition ──

func TestBuildSearchFavoriteCondition(t *testing.T) {
	// Arrange / Act
	result := BuildSearchFavoriteCondition()

	// Assert
	if !strings.Contains(result, `<d:eq>`) {
		t.Error("expected eq element")
	}
	if !strings.Contains(result, `<oc:favorite/>`) {
		t.Error("expected favorite prop")
	}
	if !strings.Contains(result, `<d:literal>1</d:literal>`) {
		t.Error("expected literal value 1")
	}
}

// ── BuildMkcolAddressbookBody ──

func TestBuildMkcolAddressbookBody(t *testing.T) {
	// Arrange / Act
	result := BuildMkcolAddressbookBody("Work Contacts")

	// Assert
	if !strings.Contains(result, `<?xml version="1.0" encoding="utf-8"?>`) {
		t.Error("expected XML declaration")
	}
	if !strings.Contains(result, `<d:mkcol`) {
		t.Error("expected mkcol root element")
	}
	if !strings.Contains(result, `<card:addressbook/>`) {
		t.Error("expected addressbook resource type")
	}
	if !strings.Contains(result, `<d:collection/>`) {
		t.Error("expected collection resource type")
	}
	if !strings.Contains(result, `<d:displayname>Work Contacts</d:displayname>`) {
		t.Error("expected displayname element")
	}
}

func TestBuildMkcolAddressbookBody_SpecialCharsEscaped(t *testing.T) {
	// Arrange / Act
	result := BuildMkcolAddressbookBody("A & B's Book")

	// Assert
	if strings.Contains(result, "A & B") {
		t.Error("expected & to be XML-escaped in displayname")
	}
	if !strings.Contains(result, "A &amp; B") {
		t.Error("expected &amp; in displayname")
	}
}

// ── ParseMultistatus ──

func TestParseMultistatus_ValidResponse(t *testing.T) {
	// Arrange
	xmlData := []byte(`<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:" xmlns:cal="urn:ietf:params:xml:ns:caldav" xmlns:oc="http://owncloud.org/ns">
  <d:response>
    <d:href>/dav/calendars/user/personal/event1.ics</d:href>
    <d:propstat>
      <d:prop>
        <d:displayname>Team Meeting</d:displayname>
        <d:getetag>"abc123"</d:getetag>
        <cal:calendar-data>BEGIN:VCALENDAR</cal:calendar-data>
      </d:prop>
      <d:status>HTTP/1.1 200 OK</d:status>
    </d:propstat>
  </d:response>
  <d:response>
    <d:href>/dav/calendars/user/personal/event2.ics</d:href>
    <d:propstat>
      <d:prop>
        <d:displayname>Sprint Review</d:displayname>
        <d:getetag>"def456"</d:getetag>
      </d:prop>
      <d:status>HTTP/1.1 200 OK</d:status>
    </d:propstat>
  </d:response>
</d:multistatus>`)

	// Act
	ms, err := ParseMultistatus(xmlData)

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ms.Responses) != 2 {
		t.Fatalf("expected 2 responses, got %d", len(ms.Responses))
	}
	if ms.Responses[0].Href != "/dav/calendars/user/personal/event1.ics" {
		t.Errorf("unexpected href: %s", ms.Responses[0].Href)
	}
	if ms.Responses[0].Propstat[0].Prop.DisplayName != "Team Meeting" {
		t.Errorf("unexpected displayname: %s", ms.Responses[0].Propstat[0].Prop.DisplayName)
	}
	if ms.Responses[0].Propstat[0].Prop.Etag != `"abc123"` {
		t.Errorf("unexpected etag: %s", ms.Responses[0].Propstat[0].Prop.Etag)
	}
	if ms.Responses[0].Propstat[0].Prop.CalendarData != "BEGIN:VCALENDAR" {
		t.Errorf("unexpected calendar-data: %s", ms.Responses[0].Propstat[0].Prop.CalendarData)
	}
	if ms.Responses[1].Propstat[0].Prop.DisplayName != "Sprint Review" {
		t.Errorf("unexpected displayname for second response: %s", ms.Responses[1].Propstat[0].Prop.DisplayName)
	}
}

func TestParseMultistatus_InvalidXml(t *testing.T) {
	// Arrange
	xmlData := []byte(`not valid xml at all <<<`)

	// Act
	ms, err := ParseMultistatus(xmlData)

	// Assert
	if err == nil {
		t.Error("expected error for invalid XML, got nil")
	}
	if ms != nil {
		t.Error("expected nil result on error")
	}
}

func TestParseMultistatus_EmptyMultistatus(t *testing.T) {
	// Arrange
	xmlData := []byte(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"></d:multistatus>`)

	// Act
	ms, err := ParseMultistatus(xmlData)

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ms.Responses) != 0 {
		t.Errorf("expected 0 responses, got %d", len(ms.Responses))
	}
}

// ── ExtractPropOK ──

func TestExtractPropOK_Returns200Prop(t *testing.T) {
	// Arrange
	r := Response{
		Href: "/some/path",
		Propstat: []Propstat{
			{
				Prop:   Prop{DisplayName: "found-me", Etag: `"etag1"`},
				Status: "HTTP/1.1 200 OK",
			},
		},
	}

	// Act
	prop := ExtractPropOK(r)

	// Assert
	if prop == nil {
		t.Fatal("expected non-nil prop")
	}
	if prop.DisplayName != "found-me" {
		t.Errorf("expected displayname 'found-me', got %q", prop.DisplayName)
	}
	if prop.Etag != `"etag1"` {
		t.Errorf("expected etag '\"etag1\"', got %q", prop.Etag)
	}
}

func TestExtractPropOK_IgnoresNon200Propstat(t *testing.T) {
	// Arrange
	r := Response{
		Href: "/some/path",
		Propstat: []Propstat{
			{
				Prop:   Prop{DisplayName: "not-found"},
				Status: "HTTP/1.1 404 Not Found",
			},
		},
	}

	// Act
	prop := ExtractPropOK(r)

	// Assert
	if prop != nil {
		t.Errorf("expected nil for 404 propstat, got: %+v", prop)
	}
}

func TestExtractPropOK_PreferFirstMatchAmongMultiplePropstats(t *testing.T) {
	// Arrange — a real WebDAV response can have multiple propstats for different statuses
	r := Response{
		Href: "/some/path",
		Propstat: []Propstat{
			{
				Prop:   Prop{DisplayName: "missing-prop"},
				Status: "HTTP/1.1 404 Not Found",
			},
			{
				Prop:   Prop{DisplayName: "present-prop"},
				Status: "HTTP/1.1 200 OK",
			},
		},
	}

	// Act
	prop := ExtractPropOK(r)

	// Assert
	if prop == nil {
		t.Fatal("expected non-nil prop")
	}
	if prop.DisplayName != "present-prop" {
		t.Errorf("expected 'present-prop', got %q", prop.DisplayName)
	}
}

func TestExtractPropOK_EmptyPropstatList(t *testing.T) {
	// Arrange
	r := Response{Href: "/some/path", Propstat: nil}

	// Act
	prop := ExtractPropOK(r)

	// Assert
	if prop != nil {
		t.Errorf("expected nil for empty propstat list, got: %+v", prop)
	}
}
