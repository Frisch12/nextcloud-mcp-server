package dav

import (
	"fmt"
	"strings"
)

// ── vCard 4.0 Builder ──

func BuildVCard(uid string, fields map[string]any) string {
	var sb strings.Builder
	sb.WriteString("BEGIN:VCARD\r\n")
	sb.WriteString("VERSION:4.0\r\n")
	fmt.Fprintf(&sb, "UID:%s\r\n", uid)

	if fn, ok := fields["fn"].(string); ok && fn != "" {
		fmt.Fprintf(&sb, "FN:%s\r\n", EscapeVCardValue("FN", fn))
	}
	if n, ok := fields["n"].(string); ok && n != "" {
		fmt.Fprintf(&sb, "N:%s\r\n", EscapeVCardValue("N", n))
	}

	writeVCardField(&sb, fields, "email", "EMAIL")
	writeVCardField(&sb, fields, "tel", "TEL")
	writeVCardField(&sb, fields, "adr", "ADR")
	writeVCardField(&sb, fields, "org", "ORG")
	writeVCardField(&sb, fields, "title", "TITLE")
	writeVCardField(&sb, fields, "note", "NOTE")
	writeVCardField(&sb, fields, "bday", "BDAY")
	writeVCardField(&sb, fields, "url", "URL")
	writeVCardField(&sb, fields, "nickname", "NICKNAME")

	sb.WriteString("END:VCARD\r\n")
	return sb.String()
}

func writeVCardField(sb *strings.Builder, fields map[string]any, jsonKey, vcardKey string) {
	val, ok := fields[jsonKey]
	if !ok {
		return
	}
	switch v := val.(type) {
	case string:
		if v != "" {
			fmt.Fprintf(sb, "%s:%s\r\n", vcardKey, EscapeVCardValue(vcardKey, v))
		}
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				fmt.Fprintf(sb, "%s:%s\r\n", vcardKey, EscapeVCardValue(vcardKey, s))
			}
		}
	}
}

// structuredVCardProps keep their semicolons: the separator is what gives the
// value its components (ADR has seven, N has five).
var structuredVCardProps = map[string]bool{"ADR": true, "N": true, "GENDER": true}

// EscapeVCardValue applies RFC 6350 §3.4 escaping. Without it a value carrying
// a newline ends the property line and everything after it is stored as further
// vCard properties — a contact note or nickname could inject arbitrary fields.
// Structured properties keep their component separator but escape everything
// else.
func EscapeVCardValue(property, value string) string {
	var sb strings.Builder
	sb.Grow(len(value))
	for _, r := range value {
		switch r {
		case '\\':
			sb.WriteString(`\\`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			// A bare CR carries no meaning of its own inside a value; dropping it
			// keeps CRLF from turning into two escapes.
		case ',':
			sb.WriteString(`\,`)
		case ';':
			if structuredVCardProps[strings.ToUpper(property)] {
				sb.WriteRune(';')
				continue
			}
			sb.WriteString(`\;`)
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// ── vCard Parser ──

// binaryVCardFields hold base64 payloads that are replaced by a size marker.
var binaryVCardFields = map[string]bool{
	"photo": true,
	"logo":  true,
	"sound": true,
	"key":   true,
}

// isURIValue reports whether a value references external content rather than
// embedding it. A "data:" URI still carries the payload inline and counts as
// binary.
func isURIValue(v string) bool {
	for _, scheme := range []string{"http://", "https://", "ftp://", "cid:"} {
		if strings.HasPrefix(strings.ToLower(v), scheme) {
			return true
		}
	}
	return false
}

func ParseVCards(data string) []map[string]any {
	var cards []map[string]any
	data = strings.ReplaceAll(data, "\r\n", "\n")

	// Unfold continuation lines
	lines := strings.Split(data, "\n")
	var unfolded []string
	for _, line := range lines {
		if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') && len(unfolded) > 0 {
			unfolded[len(unfolded)-1] += line[1:]
		} else {
			unfolded = append(unfolded, line)
		}
	}

	var current map[string]any
	inCard := false

	for _, line := range unfolded {
		if strings.HasPrefix(line, "BEGIN:VCARD") {
			current = make(map[string]any)
			inCard = true
			continue
		}
		if strings.HasPrefix(line, "END:VCARD") && inCard {
			cards = append(cards, current)
			inCard = false
			continue
		}
		if inCard && current != nil {
			key, value := parseVCardLine(line)
			if key == "" {
				continue
			}

			lk := strings.ToLower(key)
			// Embedded binaries (base64 avatars in particular) are useless to a
			// language model and dwarf everything else — a single system address
			// book weighed in at several megabytes of PHOTO data. The same
			// properties may instead hold a plain URI, which is short and worth
			// keeping.
			if binaryVCardFields[lk] && !isURIValue(value) {
				current[lk] = fmt.Sprintf("<binary, %d bytes>", len(value))
				continue
			}
			// Multi-value fields: collect as array
			if lk == "email" || lk == "tel" || lk == "adr" || lk == "url" {
				existing, ok := current[lk].([]string)
				if !ok {
					existing = []string{}
				}
				current[lk] = append(existing, value)
			} else {
				current[lk] = value
			}
		}
	}
	return cards
}

func ParseVCard(data string) map[string]any {
	cards := ParseVCards(data)
	if len(cards) > 0 {
		return cards[0]
	}
	return nil
}

func parseVCardLine(line string) (string, string) {
	keyPart, value, found := strings.Cut(line, ":")
	if !found {
		return "", ""
	}

	// Strip parameters (e.g., EMAIL;TYPE=HOME -> EMAIL)
	if before, _, hasSemi := strings.Cut(keyPart, ";"); hasSemi {
		keyPart = before
	}

	return strings.TrimSpace(keyPart), strings.TrimSpace(value)
}

// UpdateVCard replaces/adds fields in an existing vCard string.
func UpdateVCard(vcardData string, updates map[string]any) string {
	lines := strings.Split(strings.ReplaceAll(vcardData, "\r\n", "\n"), "\n")
	var result []string
	updatedKeys := make(map[string]bool)

	for _, line := range lines {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "END:VCARD") {
			// Add new fields
			for k, v := range updates {
				if updatedKeys[strings.ToUpper(k)] {
					continue
				}
				vcardKey := strings.ToUpper(k)
				if s, ok := v.(string); ok && s != "" {
					result = append(result, fmt.Sprintf("%s:%s", vcardKey, EscapeVCardValue(vcardKey, s)))
				}
			}
			result = append(result, line)
			continue
		}

		key, _ := parseVCardLine(line)
		if key == "" {
			result = append(result, line)
			continue
		}

		lk := strings.ToLower(key)
		if newVal, ok := updates[lk]; ok {
			// An empty value drops the line: that is how a caller removes a
			// property it no longer wants.
			if s, ok := newVal.(string); ok && s != "" {
				result = append(result, fmt.Sprintf("%s:%s", key, EscapeVCardValue(key, s)))
			}
			updatedKeys[strings.ToUpper(key)] = true
			continue
		}
		result = append(result, line)
	}
	return strings.Join(result, "\r\n") + "\r\n"
}
