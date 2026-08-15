package deck

import (
	"slices"
	"testing"
)

func TestParseStringList(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"single value", "alice", []string{"alice"}},
		{"several values", "alice,bob", []string{"alice", "bob"}},
		{"whitespace is trimmed", " alice , bob ", []string{"alice", "bob"}},
		{"trailing comma is ignored", "alice,", []string{"alice"}},
		{"empty input", "", []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseStringList(tc.in); !slices.Equal(got, tc.want) {
				t.Errorf("parseStringList(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestParseIntList(t *testing.T) {
	got, err := parseIntList(" 3, 12 ,7")
	if err != nil {
		t.Fatalf("parseIntList: %v", err)
	}
	if want := []int{3, 12, 7}; !slices.Equal(got, want) {
		t.Errorf("parseIntList = %v, want %v", got, want)
	}
}

func TestParseIntListRejectsNonNumeric(t *testing.T) {
	if _, err := parseIntList("3,label"); err == nil {
		t.Error("expected an error for a non-numeric label ID, got nil")
	}
}
