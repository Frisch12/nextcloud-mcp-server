package main

import (
	"github.com/mark3labs/mcp-go/server"
)

// tolerantSessionIdManager issues real session IDs but never rejects one.
//
// Sessions live in memory, so a restart of this server invalidates every ID
// its clients still hold. The default manager answers those with HTTP 404
// "Invalid session ID", and neither mcp-remote nor Claude Desktop recovers
// from that — the connection stays dead until the proxy process is killed.
// mcp-go's stateless-generating manager still validates the ID *format*,
// which rejects the empty header mcp-remote sends with its proxy handshake.
// Accepting every ID keeps clients working across restarts; all tools are
// registered globally, so no per-session state is lost by doing so.
type tolerantSessionIdManager struct {
	inner server.StatelessGeneratingSessionIdManager
}

func (m *tolerantSessionIdManager) Generate() string { return m.inner.Generate() }

func (m *tolerantSessionIdManager) Validate(string) (isTerminated bool, err error) {
	return false, nil
}

func (m *tolerantSessionIdManager) Terminate(sessionID string) (isNotAllowed bool, err error) {
	return m.inner.Terminate(sessionID)
}
