## Project Overview

Nextcloud MCP server written in Go. Exposes Nextcloud functionality (Notes, Deck, Talk, Calendar, Tasks, Files, Contacts, Search) as MCP tools via HTTP (Streamable HTTP on `/mcp`). Tech stack: Go 1.26, mcp-go v0.55.1, Docker (multi-stage, scratch base).

## Rules & Constraints

- Package structure: `internal/` with domain-based packages (not technical layers).
- `main.go` stays at root (single binary, no `cmd/`).
- `internal/nextcloud/` — client, config, registry (infrastructure).
- `internal/dav/` — WebDAV/CalDAV/CardDAV XML, iCal, vCard helpers.
- `internal/{calendar,files,contacts,notes,deck,talk,search}/` — one package per domain.
- All tools are registered globally and always listed — no per-session tool state of any kind. Per-session lazy loading (loader stubs + `ToolFilter`) was removed: Claude's clients initialize a fresh MCP session per poll/turn, so per-session visibility made loaded tools appear to vanish (see API Gotchas).
- Tools must NOT be scoped via `AddSessionTools`: session state lives in memory and mcp-go's HTTP transport only accepts its own unexported session type, so a session cannot be restored after a restart. Clients then hang permanently (see API Gotchas).
- Build: `go build -ldflags="-s -w" -o nextcloud-mcp .`
- Docker: multi-stage build with `golang:1.26-alpine` builder and `scratch` runtime.
- The compiled binary `nextcloud-mcp` is gitignored — never commit it.
- Root package spans several files; the Dockerfile copies `*.go`, not just `main.go`.
- Config file (`config.json`) and `.env` are gitignored — never commit secrets.

## Documentation

- `docs/dev/architecture.md` — system design, component overview, data flow, API protocols
- `docs/dev/project-context.md` — conventions, glossary, gotchas, anti-patterns (for AI/new devs)
- `docs/features.md` — complete tool reference with parameters, internals, app requirements
- `docs/quick-start.md` — getting started in 5 minutes

## Current State

- All tool groups implemented across 9 internal packages
- All 76 tools registered globally and always listed (lazy loading removed 2026-08-09)
- Stateful HTTP MCP server on port 8080
- Documentation updated for global tool registration

## API Gotchas (verified against Nextcloud 33.0.5)

- **Talk versions endpoints per resource:** conversations are `api/v4`, chat is `api/v1`.
  Calling `/chat` on v4 answers OCS 998, not 404.
- **WebDAV SEARCH only works on `/remote.php/dav/`**, not `/remote.php/webdav`; scope
  hrefs are then `/files/{username}/...`. The wrong endpoint answers HTTP 501.
- **Deck card reorder needs the _target_ stack in the URL path.** The handler takes
  `$stackId` and Nextcloud lets the URL segment win over the request body, so passing the
  source stack answers 200 while the card never moves. Deck's OCS routes (which omit the
  stack) are not available on this instance.
- **Deck board deletion is a soft delete** — `deletedAt` is set, the board stays in the
  API listing but answers 403 on access. Filter it out; permanent removal is not exposed
  via the API.
- **Calendar times are stored as `TZID`-qualified local values plus a VTIMEZONE block.**
  Plain UTC denotes the same instant but Nextcloud's search results render it without
  zone conversion, and recurring series drift across DST boundaries.
- **CalDAV `calendar-query` does not expand recurrences by default** — add
  `<cal:expand>` or a weekly series arrives as its master component with a DTSTART far in
  the past.
- **Claude's clients do not keep a stable MCP session.** The server log shows a fresh
  session ID on nearly every `tools/list` poll, plus parallel sessions from one client.
  Any server-side per-session state (like lazy tool visibility) silently resets between
  turns — the client then reports "tool not found" for tools it saw earlier. Never tie
  tool visibility or other behavior to a session ID.
- **A restart must not break connected clients.** Sessions live in memory, so their IDs
  become unknown after a restart. The default session manager answers those with HTTP 404
  "Invalid session ID"; mcp-remote never re-initializes and Claude Desktop keeps the dead
  proxy process across app restarts, so the connection stays broken until that process is
  killed. `tolerantSessionIdManager` (session.go) accepts every ID, and global tool
  registration means a client's calls keep working across a restart.
- The unified search tool stays `nc_search_query` (not `nc_search`) — the short name
  belonged to the removed loader stub; keeping the name spares clients a rename.
- The runtime image is `FROM scratch`: `time/tzdata` must stay imported in `main.go` or
  `time.LoadLocation` fails.

## Next Steps

- `scripts/restart-resilience-test.sh` still calls the removed `nc_deck` loader stub — needs an update
- Extend unit tests beyond `internal/dav` and `internal/nextcloud`

## Known Issues

- None
