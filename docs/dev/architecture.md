# Architecture Overview

## Table of Contents

- [System Overview](#system-overview)
- [Components](#components)
- [Data Flow](#data-flow)
- [Technology Stack](#technology-stack)
- [Nextcloud API Protocols](#nextcloud-api-protocols)
- [Key Design Decisions](#key-design-decisions)

## System Overview

The Nextcloud MCP server is a stateful HTTP service that translates MCP tool calls into Nextcloud API requests.
It acts as a protocol bridge: MCP clients (AI assistants) call tools via Streamable HTTP, and the server maps each tool to the appropriate Nextcloud API (REST, OCS, WebDAV, CalDAV, or CardDAV).

The server supports multiple Nextcloud instances simultaneously, with a named configuration system and a thread-safe client registry.
All tools are registered globally and listed unconditionally — there is no per-session tool state.

## Components

### main.go — Entry Point

- Parses `--port` CLI argument.
- Loads config from disk via `LoadConfig`.
- Creates the `Registry` (client pool).
- Registers the 4 config tools and all domain toolsets on the `MCPServer`.
- Starts the stateful HTTP server (`WithStateful(true)`) with the MCP endpoint (`/mcp`) and health check (`/health`).

### internal/nextcloud/config.go — Configuration

- **Purpose:** Persist and manage Nextcloud instance credentials.
- **Data model:** `Config` holds a map of `InstanceConfig` (host, username, password, insecure flag) plus a `default_instance` name.
- **Storage:** JSON file at `~/.config/nextcloud-mcp/config.json` (overridable via `NEXTCLOUD_MCP_CONFIG`).
- **File permissions:** Config directory `0700`, config file `0600` — credentials are stored in plaintext, so file permissions are the security boundary.

### internal/nextcloud/client.go — HTTP Client

- **Purpose:** Send authenticated HTTP requests to a single Nextcloud instance.
- **Type:** `Client` struct (created via `NewClient`).
- **Auth:** HTTP Basic Auth on every request.
- **Request methods:**
  - `DoJSON` — JSON request/response (Notes API, Deck API)
  - `DoOCS` — OCS envelope: adds `OCS-APIRequest: true` header, unwraps `{"ocs": {"meta": ..., "data": ...}}` envelope, validates meta status code (Talk API, Search API)
  - `DoXML` — XML body with custom headers (CalDAV, CardDAV, WebDAV)
  - `DoRaw` — Raw bytes with custom headers (file uploads, iCal/vCard PUT)
- **TLS:** Supports `InsecureSkipVerify` for self-signed certificates.
- **Timeout:** 30 seconds per request.

### internal/nextcloud/registry.go — Multi-Instance Management

- **Purpose:** Thread-safe pool of `Client` instances, keyed by name.
- **Concurrency:** `sync.RWMutex` protects all read/write operations.
- **Default resolution:** When a tool omits `instance`, the registry returns the client for `config.DefaultInstance`.
- **Persistence:** Every add/remove/set-default operation writes the updated config to disk immediately.

### Domain Packages (One Per Nextcloud Feature)

Each domain package lives under `internal/` and exports a single `Tools(*nextcloud.Registry) []server.ServerTool` function.
Handlers are methods on an unexported `service` struct, keeping the public API minimal.

| Package path | Domain | Nextcloud API | Tool count |
|---|---|---|---|
| `internal/notes/` | Notes | REST `/apps/notes/api/v1/notes` | 9 |
| `internal/deck/` | Deck | REST `/apps/deck/api/v1.0` | 29 |
| `internal/talk/talk.go` | Talk | OCS `/ocs/v2.php/apps/spreed/api/v4` | 8 |
| `internal/search/search.go` | Search | OCS `/ocs/v2.php/search/providers` | 3 |
| `internal/calendar/events.go` | Calendar | CalDAV `/remote.php/dav/calendars/{user}` | 10 |
| `internal/calendar/tasks.go` | Tasks | CalDAV `/remote.php/dav/calendars/{user}` (VTODO) | 5 |
| `internal/files/` | Files | WebDAV `/remote.php/webdav` + OCS Sharing API | 10 |
| `internal/contacts/contacts.go` | Contacts | CardDAV `/remote.php/dav/addressbooks/users/{user}` | 6 |

Domains whose tool set outgrew one file split it by concern: the bulk handlers live in each
package's `bulk.go`, Deck's card comments and attachments in `comments.go` / `attachments.go`,
the Files sharing API in `shares.go`. All of them are still exported through the package's single
`Tools()` function.

### Protocol Helpers

| Package path | Purpose |
|---|---|
| `internal/dav/xml.go` | WebDAV/CalDAV/CardDAV XML request builders (`PROPFIND`, `REPORT`, `MKCALENDAR`, `SEARCH`, `MKCOL`) and response parser (`Multistatus` XML deserialization) |
| `internal/dav/ical.go` | iCalendar (RFC 5545) builder for `VEVENT`/`VTODO`, parser with line unfolding, property updater for in-place edits |
| `internal/dav/vcard.go` | vCard 4.0 builder and parser with line unfolding, property updater for in-place edits |
| `internal/bulk/bulk.go` | List arguments (JSON array or comma-separated string, capped at 100), path-safety checks for IDs that land in a request path, and the per-item report the bulk tools return |

## Data Flow

### Tool Invocation (Typical Request)

```
MCP Client (AI)
  |
  | POST /mcp (Streamable HTTP)
  v
main.go (MCPServer + HTTP mux)
  |
  | route to tool handler (method on service struct)
  v
domain package (e.g., internal/notes/notes.go)
  |
  | 1. reg.GetClient(instance) -> resolve named instance
  | 2. nc.DoJSON / DoOCS / DoXML / DoRaw -> send to Nextcloud
  v
Nextcloud Server
  |
  | HTTP response (JSON / XML / raw)
  v
domain package
  |
  | parse, transform, format as JSON text
  v
MCP Client (receives tool result)
```

The server sends usage documentation to every client via the MCP
`instructions` field in the initialize response (`server.WithInstructions` in
`main.go`): instance selection and cross-domain conventions (etag workflow,
date formats, URL slugs, ID discovery chains).

### Config Modification Flow

```
MCP Client calls nc_config_add_instance
  |
  v
main.go tool handler
  |
  v
registry.AddInstance()
  |
  | 1. Lock mutex
  | 2. Update Config.Instances map
  | 3. Create new Client via NewClient(inst)
  | 4. SaveConfig to disk (JSON, 0600 permissions)
  | 5. Unlock mutex
  v
Config persisted, client ready for use
```

## Technology Stack

| Layer | Technology | Purpose |
|---|---|---|
| Language | Go 1.26 | Static binary, minimal memory |
| MCP SDK | mcp-go v0.55.1 | MCP server framework (Streamable HTTP) |
| HTTP | net/http (stdlib) | HTTP server and client |
| XML | encoding/xml (stdlib) | WebDAV/CalDAV/CardDAV parsing |
| JSON | encoding/json (stdlib) | REST API communication |
| TLS | crypto/tls (stdlib) | Optional InsecureSkipVerify |
| Docker | Multi-stage, scratch base | ~8 MB production image |

## Nextcloud API Protocols

The server uses four distinct protocols to cover all Nextcloud features:

### REST/JSON (Notes, Deck)

Standard REST with JSON bodies. No special headers required.

### OCS (Talk, Search)

Nextcloud's OCS API requires the `OCS-APIRequest: true` header.
Responses are wrapped in `{"ocs": {"meta": {...}, "data": ...}}`.
The `DoOCS` method handles this envelope transparently.
Success status codes: `100` (OCS v1) or `200` (OCS v2).

### WebDAV (Files)

Standard WebDAV over HTTP: `PROPFIND` for listing, `GET`/`PUT` for read/write, `MKCOL` for directories, `MOVE`/`COPY`/`DELETE` for file operations, `SEARCH` for server-side search with XML query bodies.

### CalDAV / CardDAV (Calendar, Tasks, Contacts)

Extensions of WebDAV for calendar and contact data:
- `REPORT` with `calendar-query` body for event/task listing with time-range filters
- `MKCALENDAR` for calendar creation
- `MKCOL` with CardDAV resourcetype for address book creation
- `PUT` with `text/calendar` or `text/vcard` content type for creating/updating entries
- iCalendar (RFC 5545) format for events and tasks
- vCard 4.0 format for contacts

## Key Design Decisions

### Internal Package Structure

All domain code lives under `internal/` with one package per Nextcloud feature.
Infrastructure code (client, config, registry) is in `internal/nextcloud/`.
Protocol helpers (iCal, vCard, WebDAV XML) are in `internal/dav/`.
This prevents accidental imports and enforces clear boundaries.

### Global Tool Registration, No Per-Session State

All tools are registered globally at startup and `tools/list` always returns the full
set. This is deliberate:

- mcp-go keeps session state in memory, so a restart of this server invalidates every
  session ID its clients hold.
- Its HTTP transport only accepts its own unexported session type, so a session cannot be
  re-registered from the outside — `AddSessionTools` then fails with `session not found`.
- mcp-remote never re-initializes on its own, and Claude Desktop keeps the proxy process
  alive across app restarts. With session-scoped tools the connection stayed broken until
  that process was killed manually.
- MCP clients do not reliably keep a stable session either: Claude's clients initialize a
  fresh session per poll or turn. An earlier design that revealed each domain's tools
  per session after a loader call broke exactly here — every fresh session reverted to
  the short list, so loaded tools appeared to vanish from the client's registry.

Because the tools are global, a call always reaches its handler. Combined with the
tolerant session ID manager (see `session.go`) — which accepts any session ID instead of
validating its existence — a connected client keeps working across a restart of this
server without any action on the client side.

### Tool Annotations

Every tool carries MCP hint annotations to signal intent to clients:
- `readOnly: true` — tool only reads data, no side effects
- `destructive: true` — tool permanently deletes or overwrites data
- `openWorld: true` — tool makes external network calls (to Nextcloud)

### Service Struct Pattern

Each domain package defines a private `service` struct holding a `*nextcloud.Registry`.
Tool handler functions are methods on this struct (`func (s *service) list(...)`).
The exported `Tools` function instantiates one `service` per call and returns the full `[]server.ServerTool` slice.
`Tools` is called once per domain at startup, so one `service` instance lives for the server's lifetime.

### In-Place iCal/vCard Editing

Calendar and contact updates use a fetch-modify-put pattern: the server fetches the current `.ics` or `.vcf` file, patches specific properties in the raw text, and PUTs it back. This preserves properties and extensions that the server does not understand, avoiding data loss.

### Client-Side Note Search

The `nc_notes_search` tool fetches all notes and filters in-memory. The Notes API does not provide a server-side search endpoint. For large note collections, the Unified Search tool (`nc_search_query` with provider `notes`) is more efficient as it runs server-side.
