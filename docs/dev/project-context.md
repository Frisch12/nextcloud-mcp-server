# Project Context: Nextcloud MCP Server

## Table of Contents

- [Project Overview](#project-overview)
- [Conventions and Patterns](#conventions-and-patterns)
- [Domain Glossary](#domain-glossary)
- [Known Gotchas and Workarounds](#known-gotchas-and-workarounds)
- [External Dependencies and Systems](#external-dependencies-and-systems)
- [Anti-Patterns](#anti-patterns)

## Project Overview

### What Is This?

An MCP server that bridges AI assistants to Nextcloud.
AI assistants call MCP tools over HTTP, and the server translates those calls into Nextcloud API requests (REST, OCS, WebDAV, CalDAV, CardDAV).

### Who Uses It?

AI assistants (via MCP clients like Claude Code) that need to interact with Nextcloud for managing notes, calendars, files, contacts, tasks, deck boards, and chat.

### Business Goals

Provide comprehensive, reliable Nextcloud integration for AI workflows with zero runtime dependencies beyond a Go binary.

## Conventions and Patterns

### One Package Per Domain

- **What:** Each Nextcloud feature lives in its own package under `internal/` (e.g., `internal/notes/`, `internal/deck/`). Each package exports a single `Tools(*nextcloud.Registry) []server.ServerTool` function.
- **Why:** Clear ownership, easy navigation. Adding a new domain means adding a new package and one `srv.AddTools` call in `main.go`.
- **Example:** `internal/notes/notes.go` exports `notes.Tools`, `internal/deck/deck.go` exports `deck.Tools`.

### Service Struct Pattern

- **What:** Each domain package defines a private `service` struct holding a `*nextcloud.Registry`. All tool handler functions are methods on this struct. The exported `Tools` function creates one `service` instance and builds the full `[]server.ServerTool` slice.
- **Why:** Groups related handlers under a single receiver, avoids closure captures of mutable state, and keeps the package's public API to a single function.
- **Example:**
  ```go
  type service struct { reg *nextcloud.Registry }
  func (s *service) list(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) { ... }
  func Tools(reg *nextcloud.Registry) []server.ServerTool {
      s := &service{reg: reg}
      return []server.ServerTool{{ Tool: mcp.NewTool("nc_notes_list", ...), Handler: s.list }, ...}
  }
  ```

### Global Tool Registration

- **What:** Every tool is registered globally at startup and `tools/list` always returns the full set. There is no per-session tool state.
- **Why:** MCP clients do not reliably keep a stable session — Claude's clients initialize a fresh session per poll or turn. Two earlier designs failed on this: session-scoped tools (`AddSessionTools`) broke across server restarts, and per-session lazy loading behind loader stubs broke because every fresh client session reverted to the short list, making loaded tools appear to vanish. Clients that need a small tool surface defer tools on their side (e.g. tool search).
- **Note:** Do not reintroduce session-dependent tool visibility in any form (see "A Server Restart Must Not Strand Connected Clients").

### Registry Pattern for Multi-Instance

- **What:** All tool handlers receive a `*nextcloud.Registry` (not a direct client). They call `reg.GetClient(instance)` where `instance` comes from the tool's optional `instance` parameter.
- **Why:** Supports multiple Nextcloud instances without duplicating tool definitions. Empty instance string resolves to the default.
- **Example:** Every tool handler starts with `nc, err := reg.GetClient(req.GetString("instance", ""))`.

### Tool Error Handling

- **What:** Tool handlers never return Go errors. All failures are returned as `mcp.NewToolResultError(message)` with a `nil` error.
- **Why:** MCP tool errors should be user-visible messages, not transport errors. Returning a Go error would break the MCP protocol flow.

### Fetch-Modify-Put for CalDAV/CardDAV

- **What:** Update operations fetch the current `.ics`/`.vcf`, patch properties in the raw text, and PUT back the modified content.
- **Why:** Preserves unknown properties, extensions, and formatting that the server does not parse. Avoids data loss when Nextcloud or third-party clients add custom properties.

### OCS Envelope Unwrapping

- **What:** The `DoOCS` method on `Client` automatically adds the `OCS-APIRequest: true` header, parses the `{"ocs": {"meta": ..., "data": ...}}` envelope, validates the meta status code, and returns only the `data` field.
- **Why:** Every OCS endpoint uses this envelope. Handling it once in the client eliminates repetitive parsing in every tool handler.

### Bulk Tools Loop Server-Side and Report Per Item

- **What:** `nc_deck_bulk_cards`, `nc_tasks_bulk`, `nc_notes_bulk` and `nc_files_bulk` take one `action` and a list of IDs, then iterate sequentially. An item that fails is recorded and the loop continues; the result reads `done: 18 of 20 cards` followed by one line per failure. `internal/bulk` holds the shared parts: list parsing (JSON array or comma-separated string, capped at 100), the path-safety checks, and the report.
- **Why:** Twenty single calls cost twenty round trips and twenty turns' worth of tokens for what is a for-loop on the server. Best effort rather than transactional because none of the underlying APIs offer a transaction — aborting halfway would leave the caller with a partially applied change and no record of which half.
- **How to extend it:** Each bulk handler calls the same core functions as the matching single-item tool (`markCardDone`, `patchCard`, `applyTaskUpdate`, `removePath`, …), so the two cannot drift apart. Add the core function first, then wire both tools to it. Everything the action needs beyond the item ID is validated before the first request, so a missing `board_id` fails the call once instead of once per card.

### Compact Responses for List Operations

- **What:** List tools (notes, conversations, boards, etc.) extract only the essential fields into a compact JSON array rather than returning the full API response.
- **Why:** MCP tool results should be concise. Full Nextcloud API responses contain many fields irrelevant to the AI assistant.

## Domain Glossary

| Term | Meaning in This Project | Common Misunderstanding |
|---|---|---|
| Instance | A named Nextcloud server configuration (host + credentials) | Not a running process — it is a config entry |
| Registry | Thread-safe map of instance name to HTTP client | Not a service registry — it is an in-memory client pool |
| Tool | An MCP tool — a function callable by AI assistants | Not a CLI command |
| OCS | Nextcloud's "Open Collaboration Services" API envelope | Not a separate protocol — it is a JSON wrapper over HTTP |
| CalDAV | Calendar protocol (WebDAV extension for iCalendar) | Not a REST API — uses PROPFIND/REPORT/PUT methods |
| CardDAV | Contacts protocol (WebDAV extension for vCard) | Not a REST API — uses PROPFIND/PUT/MKCOL methods |
| Multistatus | XML response format for WebDAV/CalDAV/CardDAV listing operations | Not an error — HTTP 207 is the success code for multi-resource responses |
| ETag | Optimistic locking token for Notes API updates | Not a cache header in this context — it is a conflict detection mechanism |
| Stack | A column in a Deck board (e.g., "To Do", "Doing", "Done") | Not a tech stack |
| Token | Conversation identifier in Talk (not an auth token) | Not a JWT or session token |

## Known Gotchas and Workarounds

### Notes Search Is Client-Side

- **Where:** `internal/notes/notes.go`, `nc_notes_search` tool
- **What it looks like:** The search tool fetches ALL notes and filters in memory.
- **Why it exists:** The Nextcloud Notes REST API has no server-side search endpoint. The `nc_notes_search` tool provides a convenient interface but is not efficient for large note collections.
- **What to do:** For performance-critical searches, use `nc_search_query` with provider `notes` instead, which uses Nextcloud's server-side Unified Search.

### ETag Quoting for Notes Updates

- **Where:** `internal/notes/notes.go`, `nc_notes_update` tool
- **What it looks like:** The ETag is wrapped in `fmt.Sprintf("%q", etag)` which adds escaped quotes.
- **Why it exists:** The Notes API requires the `If-Match` header value to be a quoted string per HTTP spec. The ETag from the API response may or may not include quotes.
- **What to do:** Do not change this formatting. If updates fail with 412 Precondition Failed, the ETag value has likely changed (concurrent modification).

### Calendar and Tasks Share the Same Path

- **Where:** `internal/calendar/events.go` and `internal/calendar/tasks.go`
- **What it looks like:** Both use `calendarBasePath(nc)` which resolves to `/remote.php/dav/calendars/{username}`. Tasks are VTODOs stored in the same calendars as VEVENTs.
- **Why it exists:** CalDAV stores both events and tasks in the same calendar collections. A "task list" in Nextcloud is just a calendar that happens to contain VTODOs.
- **What to do:** Use the correct component type filter (`VEVENT` vs `VTODO`) in CalDAV queries. Both can coexist in the same calendar.

### Binary File Handling in Files

- **Where:** `internal/files/files.go`, `nc_files_read` and `nc_files_write`
- **What it looks like:** Read returns base64 for non-UTF8 content. Write accepts base64 input when `content_type` ends with `;base64`.
- **Why it exists:** MCP tool results are text-based. Binary files must be encoded to pass through the MCP protocol.
- **What to do:** Always check if read content starts with `[binary,` prefix. For writing binary, set `content_type` to e.g. `image/png;base64`.

### WebDAV MOVE/COPY Requires Full URL Destination

- **Where:** `internal/files/files.go`, `nc_files_move` and `nc_files_copy`
- **What it looks like:** The `Destination` header is constructed as `nc.BaseURL() + webdavPath + "/..."` (full URL, not relative path).
- **Why it exists:** WebDAV spec requires the Destination header to be an absolute URL.
- **What to do:** Do not change this to a relative path — it will break.

### SEARCH Lives on a Different Endpoint Than the Rest of Files

- **Where:** `internal/files/files.go`, `nc_files_search` (`davPath` vs `webdavPath`)
- **What it looks like:** File operations use `/remote.php/webdav`, but SEARCH goes to `/remote.php/dav/` with scope hrefs of the form `/files/{username}/...`.
- **Why it exists:** Nextcloud registers the SEARCH plugin only on the dav endpoint. Against `/remote.php/webdav` Sabre answers HTTP 501 `NotImplemented`.
- **What to do:** Do not "unify" the two constants.

### Talk Versions Its Endpoints Per Resource

- **Where:** `internal/talk/talk.go`, `talkRoomAPI` (v4) and `talkChatAPI` (v1)
- **What it looks like:** Conversations use `api/v4`, chat uses `api/v1`.
- **Why it exists:** Talk did not move the chat endpoints along with the room API.
- **What to do:** Calling `/chat` on v4 answers OCS 998 ("Invalid query"), which looks like a malformed request rather than a wrong path. Whenever an OCS call returns 998, check the endpoint and version before the payload.

### Deck Reorder Takes the Target Stack From the URL

- **Where:** `internal/deck/deck.go`, `reorderCard`
- **What it looks like:** The path is built with `target_stack_id`, not with the card's current `stack_id`.
- **Why it exists:** Deck's handler binds `$stackId` from the route, and Nextcloud's dispatcher gives URL segments precedence over the request body. Passing the source stack answers HTTP 200 while the card never moves — a silent no-op.
- **What to do:** Keep the target stack in the path. Deck's OCS routes (which omit the stack) are not available on every installation.

### Deleting a Deck Board Is a Soft Delete

- **Where:** `internal/deck/deck.go`, `listBoards` and `deleteBoard`
- **What it looks like:** `listBoards` skips entries with `deletedAt > 0`.
- **Why it exists:** Deck moves deleted boards to a trash. They keep appearing in `GET /boards` but answer HTTP 403 on access.
- **What to do:** Permanent deletion is not available through the API — only the web UI's trash or the retention job removes a board.

### Calendar Times Carry a TZID, Not a Z

- **Where:** `internal/calendar/events.go` (`icalTime`, `timezoneID`), `internal/dav/ical.go` (`BuildVTimezone`)
- **What it looks like:** With a timezone configured, events are written as `DTSTART;TZID=<zone>` plus a generated `VTIMEZONE` block. Only without a configured zone are values written as UTC.
- **Why it exists:** A bare UTC value denotes the same instant, but Nextcloud's Unified Search renders it without zone conversion, and recurring series shift by an hour across a DST boundary.
- **What to do:** Keep the UTC path for the unconfigured case — a local value without a zone would be a floating time that each client reads differently.

### CalDAV Does Not Expand Recurrences On Its Own

- **Where:** `internal/dav/xml.go`, `BuildCalendarQueryBody`
- **What it looks like:** A `cal:expand` element is added whenever a time range is queried.
- **Why it exists:** A time-range filter matches a recurring series but returns its master component, whose DTSTART may lie months in the past. Without expansion, "upcoming events" lists the past and availability lookups miss every occurrence.
- **What to do:** Do not remove the expand element; the alternative is a client-side RRULE implementation.

### A Server Restart Must Not Strand Connected Clients

- **Where:** `main.go`, `session.go` (`tolerantSessionIdManager`)
- **What it looks like:** Domain tools are registered globally, instead of being attached to a session with `AddSessionTools`.
- **Why it exists:** Session state lives in this process's memory. After a restart every client still sends the session ID it was given, and the default session manager answers those with HTTP 404 `Invalid session ID`. mcp-remote never re-initializes on its own, and Claude Desktop keeps that proxy process alive across app restarts — so the connection stays dead until the process is killed by hand. Attaching tools to a restored session does not help either: mcp-go's HTTP transport only accepts its own unexported session type, so `AddSessionTools` answers `session not found`.
- **What to do:** Do not reintroduce `AddSessionTools`. Verify changes to this area with `scripts/restart-resilience-test.sh`, which drives a real mcp-remote proxy through a container restart and checks that a tool call still succeeds without any reload.

### The Unified Search Tool Is Named nc_search_query

- **Where:** `internal/search/search.go`
- **What it looks like:** The provider search tool is called `nc_search_query`, not `nc_search`.
- **Why it exists:** The shorter name was historically taken by the `nc_search` loader stub of the removed lazy-loading design. The name is kept so existing clients and prompts keep working.

## External Dependencies and Systems

| System | Purpose | Limitations | Notes |
|---|---|---|---|
| Nextcloud | Target system for all operations | Requires app password (not regular password) | Minimum version not formally tested; uses stable APIs |
| Notes app | Notes CRUD | Must be installed on the Nextcloud instance | REST API v1 |
| Deck app | Kanban boards | Must be installed on the Nextcloud instance | REST API v1.0 |
| Talk app (Spreed) | Chat/messaging | Must be installed on the Nextcloud instance | OCS API v4 |
| Tasks app | Task management UI | Optional — tasks work via CalDAV regardless | VTODOs are standard CalDAV |
| Fulltextsearch | Content search in files | Optional — degrades gracefully to filename search | Needs Elasticsearch/OpenSearch backend |

## Anti-Patterns

### Do Not Return Go Errors From Tool Handlers

- **Do not:** Return `(nil, err)` from a tool handler function.
- **Because:** MCP treats Go-level errors as transport failures, not user-visible messages. The AI assistant receives no useful information.
- **Instead:** Return `(mcp.NewToolResultError(err.Error()), nil)` — this sends the error message as a tool result that the AI can read and act on.

### Do Not Parse Full Nextcloud Responses Into Structs

- **Do not:** Define comprehensive Go structs for Nextcloud API responses.
- **Because:** The server only needs a few fields from each response. Full struct definitions would require constant maintenance as Nextcloud APIs evolve.
- **Instead:** Use `map[string]any` for JSON responses and extract only the fields needed for the tool result.

### Do Not Store State Between Tool Calls

- **Do not:** Cache API responses, store session tokens, or maintain request context between tool invocations.
- **Because:** Each tool call is independent. Caching would introduce consistency issues with multi-client scenarios.
- **Instead:** Each tool call makes fresh API requests. The only persistent state is the instance configuration.
