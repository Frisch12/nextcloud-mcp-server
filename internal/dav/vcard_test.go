package dav

import (
	"strings"
	"testing"
)

// ── BuildVCard ──

func TestBuildVCard_AllFields(t *testing.T) {
	// Arrange
	uid := "uid-12345@example.com"
	fields := map[string]any{
		"fn":       "Jane Doe",
		"n":        "Doe;Jane;;;",
		"email":    "jane@example.com",
		"tel":      "+49 123 456789",
		"org":      "ACME Corp",
		"title":    "Engineer",
		"note":     "Met at conference",
		"bday":     "1990-01-15",
		"url":      "https://example.com",
		"nickname": "JD",
	}

	// Act
	result := BuildVCard(uid, fields)

	// Assert
	if !strings.HasPrefix(result, "BEGIN:VCARD\r\n") {
		t.Error("expected output to start with BEGIN:VCARD")
	}
	if !strings.HasSuffix(result, "END:VCARD\r\n") {
		t.Error("expected output to end with END:VCARD")
	}
	if !strings.Contains(result, "VERSION:4.0") {
		t.Error("expected VERSION:4.0")
	}
	if !strings.Contains(result, "UID:uid-12345@example.com") {
		t.Error("expected UID field")
	}
	if !strings.Contains(result, "FN:Jane Doe") {
		t.Error("expected FN field")
	}
	if !strings.Contains(result, "N:Doe;Jane;;;") {
		t.Error("expected N field")
	}
	if !strings.Contains(result, "EMAIL:jane@example.com") {
		t.Error("expected EMAIL field")
	}
	if !strings.Contains(result, "TEL:+49 123 456789") {
		t.Error("expected TEL field")
	}
	if !strings.Contains(result, "ORG:ACME Corp") {
		t.Error("expected ORG field")
	}
	if !strings.Contains(result, "TITLE:Engineer") {
		t.Error("expected TITLE field")
	}
	if !strings.Contains(result, "NOTE:Met at conference") {
		t.Error("expected NOTE field")
	}
	if !strings.Contains(result, "BDAY:1990-01-15") {
		t.Error("expected BDAY field")
	}
	if !strings.Contains(result, "URL:https://example.com") {
		t.Error("expected URL field")
	}
	if !strings.Contains(result, "NICKNAME:JD") {
		t.Error("expected NICKNAME field")
	}
}

func TestBuildVCard_EmptyStringFieldsOmitted(t *testing.T) {
	// Arrange
	fields := map[string]any{
		"fn":    "Only Name",
		"email": "",
		"org":   "",
	}

	// Act
	result := BuildVCard("uid@test", fields)

	// Assert
	if !strings.Contains(result, "FN:Only Name") {
		t.Error("expected FN to be present")
	}
	if strings.Contains(result, "EMAIL:") {
		t.Error("expected empty EMAIL to be omitted")
	}
	if strings.Contains(result, "ORG:") {
		t.Error("expected empty ORG to be omitted")
	}
}

func TestBuildVCard_MultiValueEmailAndTel(t *testing.T) {
	// Arrange — multiple email and tel values as []any
	fields := map[string]any{
		"email": []any{"primary@example.com", "secondary@example.com"},
		"tel":   []any{"+1 555 0001", "+1 555 0002"},
	}

	// Act
	result := BuildVCard("uid@test", fields)

	// Assert
	if strings.Count(result, "EMAIL:") != 2 {
		t.Errorf("expected 2 EMAIL lines, got %d", strings.Count(result, "EMAIL:"))
	}
	if !strings.Contains(result, "EMAIL:primary@example.com") {
		t.Error("expected first EMAIL value")
	}
	if !strings.Contains(result, "EMAIL:secondary@example.com") {
		t.Error("expected second EMAIL value")
	}
	if strings.Count(result, "TEL:") != 2 {
		t.Errorf("expected 2 TEL lines, got %d", strings.Count(result, "TEL:"))
	}
}

// ── ParseVCard ──

func TestParseVCard_ParsesSingleCard(t *testing.T) {
	// Arrange
	vcard := "BEGIN:VCARD\r\n" +
		"VERSION:4.0\r\n" +
		"UID:test-uid-001@example.com\r\n" +
		"FN:John Smith\r\n" +
		"EMAIL:john@example.com\r\n" +
		"ORG:Example Ltd\r\n" +
		"END:VCARD\r\n"

	// Act
	card := ParseVCard(vcard)

	// Assert
	if card == nil {
		t.Fatal("expected non-nil card")
	}
	if card["uid"] != "test-uid-001@example.com" {
		t.Errorf("expected uid 'test-uid-001@example.com', got %v", card["uid"])
	}
	if card["fn"] != "John Smith" {
		t.Errorf("expected fn 'John Smith', got %v", card["fn"])
	}
	if card["org"] != "Example Ltd" {
		t.Errorf("expected org 'Example Ltd', got %v", card["org"])
	}
}

func TestParseVCard_ReturnsNilForEmptyInput(t *testing.T) {
	// Arrange / Act
	card := ParseVCard("")

	// Assert
	if card != nil {
		t.Errorf("expected nil for empty input, got: %v", card)
	}
}

func TestParseVCard_ReturnsNilForInvalidVCardData(t *testing.T) {
	// Arrange — no BEGIN:VCARD / END:VCARD wrapping
	card := ParseVCard("this is not a vcard at all")

	// Assert
	if card != nil {
		t.Errorf("expected nil for invalid data, got: %v", card)
	}
}

// ── ParseVCards ──

func TestParseVCards_ParsesMultipleCards(t *testing.T) {
	// Arrange
	vcards := "BEGIN:VCARD\r\n" +
		"VERSION:4.0\r\n" +
		"FN:First Person\r\n" +
		"UID:uid-001@test\r\n" +
		"END:VCARD\r\n" +
		"BEGIN:VCARD\r\n" +
		"VERSION:4.0\r\n" +
		"FN:Second Person\r\n" +
		"UID:uid-002@test\r\n" +
		"END:VCARD\r\n"

	// Act
	cards := ParseVCards(vcards)

	// Assert
	if len(cards) != 2 {
		t.Fatalf("expected 2 cards, got %d", len(cards))
	}
	if cards[0]["fn"] != "First Person" {
		t.Errorf("expected first card fn 'First Person', got %v", cards[0]["fn"])
	}
	if cards[1]["fn"] != "Second Person" {
		t.Errorf("expected second card fn 'Second Person', got %v", cards[1]["fn"])
	}
}

func TestParseVCards_MultiValueEmailCollectedAsSlice(t *testing.T) {
	// Arrange
	vcard := "BEGIN:VCARD\r\n" +
		"FN:Multi Email\r\n" +
		"EMAIL:work@example.com\r\n" +
		"EMAIL:home@example.com\r\n" +
		"END:VCARD\r\n"

	// Act
	cards := ParseVCards(vcard)

	// Assert
	if len(cards) != 1 {
		t.Fatalf("expected 1 card, got %d", len(cards))
	}
	emails, ok := cards[0]["email"].([]string)
	if !ok {
		t.Fatalf("expected email to be []string, got %T", cards[0]["email"])
	}
	if len(emails) != 2 {
		t.Errorf("expected 2 email values, got %d", len(emails))
	}
	if emails[0] != "work@example.com" {
		t.Errorf("expected first email 'work@example.com', got %q", emails[0])
	}
	if emails[1] != "home@example.com" {
		t.Errorf("expected second email 'home@example.com', got %q", emails[1])
	}
}

func TestParseVCards_MultiValueTelCollectedAsSlice(t *testing.T) {
	// Arrange
	vcard := "BEGIN:VCARD\r\n" +
		"FN:Multi Tel\r\n" +
		"TEL:+1 555 0001\r\n" +
		"TEL:+1 555 0002\r\n" +
		"TEL:+1 555 0003\r\n" +
		"END:VCARD\r\n"

	// Act
	cards := ParseVCards(vcard)

	// Assert
	if len(cards) != 1 {
		t.Fatalf("expected 1 card, got %d", len(cards))
	}
	tels, ok := cards[0]["tel"].([]string)
	if !ok {
		t.Fatalf("expected tel to be []string, got %T", cards[0]["tel"])
	}
	if len(tels) != 3 {
		t.Errorf("expected 3 tel values, got %d", len(tels))
	}
}

func TestParseVCards_StripsParamsFromKey(t *testing.T) {
	// Arrange — EMAIL;TYPE=HOME:value
	vcard := "BEGIN:VCARD\r\n" +
		"FN:Test\r\n" +
		"EMAIL;TYPE=HOME:home@example.com\r\n" +
		"END:VCARD\r\n"

	// Act
	cards := ParseVCards(vcard)

	// Assert
	if len(cards) != 1 {
		t.Fatalf("expected 1 card, got %d", len(cards))
	}
	emails, ok := cards[0]["email"].([]string)
	if !ok {
		t.Fatalf("expected email to be []string, got %T", cards[0]["email"])
	}
	if len(emails) != 1 || emails[0] != "home@example.com" {
		t.Errorf("expected ['home@example.com'], got %v", emails)
	}
}

func TestParseVCards_EmptyInputReturnsEmptySlice(t *testing.T) {
	// Arrange / Act
	cards := ParseVCards("")

	// Assert
	if len(cards) != 0 {
		t.Errorf("expected 0 cards for empty input, got %d", len(cards))
	}
}

// ── UpdateVCard ──

func TestUpdateVCard_ReplacesExistingField(t *testing.T) {
	// Arrange
	original := "BEGIN:VCARD\r\n" +
		"VERSION:4.0\r\n" +
		"FN:Old Name\r\n" +
		"ORG:Old Corp\r\n" +
		"END:VCARD\r\n"
	updates := map[string]any{
		"fn": "New Name",
	}

	// Act
	result := UpdateVCard(original, updates)

	// Assert
	if !strings.Contains(result, "FN:New Name") {
		t.Error("expected FN to be updated to 'New Name'")
	}
	if strings.Contains(result, "FN:Old Name") {
		t.Error("expected old FN value to be removed")
	}
	// Other fields must be preserved
	if !strings.Contains(result, "ORG:Old Corp") {
		t.Error("expected ORG to be preserved")
	}
}

func TestUpdateVCard_AddsNewField(t *testing.T) {
	// Arrange
	original := "BEGIN:VCARD\r\n" +
		"VERSION:4.0\r\n" +
		"FN:Existing Name\r\n" +
		"END:VCARD\r\n"
	updates := map[string]any{
		"title": "Senior Engineer",
	}

	// Act
	result := UpdateVCard(original, updates)

	// Assert
	if !strings.Contains(result, "TITLE:Senior Engineer") {
		t.Error("expected new TITLE field to be added")
	}
	if !strings.Contains(result, "FN:Existing Name") {
		t.Error("expected existing FN to be preserved")
	}
}

func TestUpdateVCard_EmptyStringValueOmitsField(t *testing.T) {
	// Arrange
	original := "BEGIN:VCARD\r\n" +
		"VERSION:4.0\r\n" +
		"FN:Name\r\n" +
		"NOTE:Remove me\r\n" +
		"END:VCARD\r\n"
	updates := map[string]any{
		"note": "",
	}

	// Act
	result := UpdateVCard(original, updates)

	// Assert — empty string means the field is dropped (not replaced with blank value)
	if strings.Contains(result, "NOTE:Remove me") {
		t.Error("expected NOTE to be removed when update value is empty string")
	}
	// An empty NOTE line should also not be added
	if strings.Contains(result, "NOTE:") {
		t.Error("expected no NOTE line when update value is empty string")
	}
}

func TestUpdateVCard_OutputHasValidStructure(t *testing.T) {
	// Arrange
	original := "BEGIN:VCARD\r\n" +
		"VERSION:4.0\r\n" +
		"FN:Test\r\n" +
		"END:VCARD\r\n"
	updates := map[string]any{
		"org": "New Org",
	}

	// Act
	result := UpdateVCard(original, updates)

	// Assert
	if !strings.Contains(result, "BEGIN:VCARD") {
		t.Error("expected BEGIN:VCARD in result")
	}
	if !strings.Contains(result, "END:VCARD") {
		t.Error("expected END:VCARD in result")
	}
}

func TestParseVCard_ReplacesBinaryPhotoWithMarker(t *testing.T) {
	// Arrange — a real system address book carries base64 avatars that dwarf
	// every other field.
	data := "BEGIN:VCARD\r\n" +
		"VERSION:4.0\r\n" +
		"UID:uid-p@test\r\n" +
		"FN:Jane Doe\r\n" +
		"PHOTO;ENCODING=b;TYPE=PNG:iVBORw0KGgoAAAANSUhEUg\r\n" +
		"END:VCARD\r\n"

	// Act
	card := ParseVCard(data)

	// Assert
	if card["fn"] != "Jane Doe" {
		t.Errorf("expected FN to survive, got %v", card["fn"])
	}
	photo, _ := card["photo"].(string)
	if !strings.HasPrefix(photo, "<binary,") {
		t.Errorf("expected photo to be replaced by a size marker, got %q", photo)
	}
	if strings.Contains(photo, "iVBORw0KGgo") {
		t.Error("expected raw base64 payload to be dropped")
	}
}

func TestParseVCard_KeepsPhotoGivenAsURI(t *testing.T) {
	// Arrange — vCard 4.0 allows PHOTO to reference external content
	data := "BEGIN:VCARD\r\nVERSION:4.0\r\nFN:Jane Doe\r\n" +
		"PHOTO;VALUE=URI:https://example.com/jane.png\r\nEND:VCARD\r\n"

	// Act
	card := ParseVCard(data)

	// Assert — the reference is short and useful, so it must survive
	if got, _ := card["photo"].(string); got != "https://example.com/jane.png" {
		t.Errorf("expected the URI to be preserved, got %q", got)
	}
}

func TestEscapeVCardValue(t *testing.T) {
	tests := []struct {
		name     string
		property string
		in       string
		want     string
	}{
		{
			// Without escaping everything after the newline is stored as
			// further vCard properties.
			name: "newline cannot end the property line", property: "NICKNAME",
			in: "e2e\r\nX-INJECTED:value", want: `e2e\nX-INJECTED:value`,
		},
		{name: "semicolon is escaped in text values", property: "NOTE", in: "a;b", want: `a\;b`},
		{name: "comma is escaped", property: "NOTE", in: "a,b", want: `a\,b`},
		{name: "backslash is doubled", property: "NOTE", in: `a\b`, want: `a\\b`},
		{
			// ADR is structured: its semicolons separate the seven components.
			name: "structured values keep their separators", property: "ADR",
			in: ";;Musterstr. 1;Berlin;;12345;Germany", want: ";;Musterstr. 1;Berlin;;12345;Germany",
		},
		{name: "plain text is untouched", property: "FN", in: "Dennis Fricke", want: "Dennis Fricke"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := EscapeVCardValue(tc.property, tc.in); got != tc.want {
				t.Errorf("EscapeVCardValue(%q, %q) = %q, want %q", tc.property, tc.in, got, tc.want)
			}
		})
	}
}

func TestBuildVCardEscapesInjectedProperties(t *testing.T) {
	card := BuildVCard("uid-1", map[string]any{
		"fn":       "Test",
		"nickname": "e2e\r\nX-INJECTED:value",
	})
	// Escaped correctly, the payload stays inside the NICKNAME value; a failure
	// would show up as a line of its own.
	for line := range strings.SplitSeq(card, "\r\n") {
		if strings.HasPrefix(line, "X-INJECTED") {
			t.Errorf("an injected property survived into the vCard:\n%s", card)
		}
	}
}

func TestUpdateVCardRemovesPropertyOnEmptyValue(t *testing.T) {
	original := "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:uid-1\r\nFN:Test\r\nNICKNAME:old\r\nEND:VCARD\r\n"
	got := UpdateVCard(original, map[string]any{"nickname": ""})
	if strings.Contains(got, "NICKNAME") {
		t.Errorf("an empty value should remove the property:\n%s", got)
	}
	if !strings.Contains(got, "FN:Test") {
		t.Error("an unrelated property was dropped")
	}
}
