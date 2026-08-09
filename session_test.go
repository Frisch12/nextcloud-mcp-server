package main

import (
	"testing"
)

func TestTolerantSessionIdManager_AcceptsAnythingIncludingEmpty(t *testing.T) {
	// Arrange
	m := &tolerantSessionIdManager{}

	// Act / Assert — an unknown, malformed or missing ID must not be rejected;
	// rejecting it is what left clients permanently disconnected.
	for _, id := range []string{"", "garbage", "mcp-session-not-a-uuid", m.Generate()} {
		if terminated, err := m.Validate(id); err != nil || terminated {
			t.Errorf("Validate(%q) = (%v, %v), want (false, nil)", id, terminated, err)
		}
	}

	// And it still issues usable IDs.
	if m.Generate() == "" {
		t.Error("expected Generate to return a session ID")
	}
}
