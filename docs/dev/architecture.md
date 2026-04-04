# Architecture Overview

## Table of Contents

- [System Overview](#system-overview)
- [Components](#components)
- [Data Flow](#data-flow)
- [Technology Stack](#technology-stack)
- [Nextcloud API Protocols](#nextcloud-api-protocols)
- [Key Design Decisions](#key-design-decisions)

## System Overview

The Nextcloud MCP server is a stateless HTTP service that translates MCP tool calls into Nextcloud API requests.
It acts as a protocol bridge: MCP clients (AI assistants) call tools via Streamable HTTP, and the server maps each tool to the appropriate Nextcloud API (REST, OCS, WebDAV, CalDAV, or CardDAV).

The server supports multiple Nextcloud instances simultaneously, with a named configuration system and a thread-safe client registry.

## Components

### main.go -- Entry Point

- Parses `--port` CLI argument.
- Loads config from disk via `LoadConfig`.
- Creates the `Registry` (client pool).
- Registers all tool groups on the `MCPServer`.
- Starts the HTTP server with the MCP endpoint (`/mcp`) and health check (`/health`).

### config.go -- Configuration

- **Purpose:** Persist and manage Nextcloud instance credentials.
- **Data model:** `Config` holds a map of `InstanceConfig` (host, username, password, insecure flag) plus a `default_instance` name.
- **Storage:** JSON file at `~/.config/nextcloud-mcp/config.json` (overridable via `NEXTCLOUD_MCP_CONFIG`).
- **File permissions:** Config directory `0700`, config file `0600` -- credentials are stored in plaintext, so file permissions are the security boundary.

### client.go -- HTTP Client

- **Purpose:** Send authenticated HTTP requests to a single Nextcloud instance.
- **Auth:** HTTP Basic Auth on every request.
- **Request methods:**
  - `doJSON` -- JSON request/response (Notes API, Deck API)
  - `doOCS` -- OCS envelope: adds `OCS-APIRequest: true` header, unwraps `{"ocs": {"meta": ..., "data": ...}}` envelope, validates meta status code (Talk API, Search API)
  - `doXML` -- XML body with custom headers (CalDAV, CardDAV, WebDAV)
  - `doRaw` -- Raw bytes with custom headers (file uploads, iCal/vCard PUT)
- **TLS:** Supports `InsecureSkipVerify` for self-signed certificates.
- **Timeout:** 30 seconds per request.

### registry.go -- Multi-Instance Management

- **Purpose:** Thread-safe pool of `NextcloudClient` instances, keyed by name.
- **Concurrency:** `sync.RWMutex` protects all read/write operations.
- **Default resolution:** When a tool omits `instance`, the registry returns the client for `config.DefaultInstance`.
- **Persistence:** Every add/remove/set-default operation writes the updated config to disk immediately.

### Domain Files (One Per Nextcloud Feature)

Each domain file follows the same pattern: a `registerXxxTools` function that adds tools to the MCPServer.

| File | Domain | Nextcloud API | Tool Count |
|------|--------|---------------|------------|
| `notes.go` | Notes | REST `/apps/notes/api/v1/notes` | 8 |
| `deck.go` | Deck | REST `/apps/deck/api/v1.0` | 22 |
| `talk.go` | Talk | OCS `/ocs/v2.php/apps/spreed/api/v4` | 8 |
| `search.go` | Search | OCS `/ocs/v2.php/search/providers` | 3 |
| `calendar.go` | Calendar | CalDAV `/remote.php/dav/calendars/{user}` | 11 |
| `tasks.go` | Tasks | CalDAV `/remote.php/dav/calendars/{user}` (VTODO) | 4 |
| `files.go` | Files | WebDAV `/remote.php/webdav` | 11 |
| `contacts.go` | Contacts | CardDAV `/remote.php/dav/addressbooks/users/{user}` | 6 |

### Protocol Helpers

| File | Purpose |
|------|---------|
| `xml.go` | WebDAV/CalDAV/CardDAV XML request builders (`PROPFIND`, `REPORT`, `MKCALENDAR`, `SEARCH`, `MKCOL`) and response parser (`Multistatus` XML deserialization) |
| `ical.go` | iCalendar (RFC 5545) builder for `VEVENT`/`VTODO`, parser with line unfolding, property updater for in-place edits |
| `vcard.go` | vCard 4.0 builder and parser with line unfolding, property updater for in-place edits |

## Data Flow

### Tool Invocation (Typical Request)

```
MCP Client (AI)
  |
  | POST /mcp (Streamable HTTP)
  v
main.go (MCPServer + HTTP mux)
  |
  | route to tool handler
  v
domain file (e.g., notes.go)
  |
  | 1. reg.GetClient(instance) -> resolve named instance
  | 2. nc.doJSON / doOCS / doXML / doRaw -> send to Nextcloud
  v
Nextcloud Server
  |
  | HTTP response (JSON / XML / raw)
  v
domain file
  |
  | parse, transform, format as JSON text
  v
MCP Client (receives tool result)
```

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
  | 3. Create new NextcloudClient
  | 4. SaveConfig to disk (JSON, 0600 permissions)
  | 5. Unlock mutex
  v
Config persisted, client ready for use
```

## Technology Stack

| Layer | Technology | Purpose |
|-------|-----------|---------|
| Language | Go 1.24 | Static binary, minimal memory |
| MCP SDK | mcp-go v0.46.0 | MCP server framework (Streamable HTTP) |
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
The `doOCS` method handles this envelope transparently.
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

### Flat Package Structure

All code lives in `package main` at the project root. This is intentional for a focused, single-purpose server with no reusable library concerns. Each domain gets its own file for readability without introducing package boundaries.

### Stateless Server

The server holds no session state. The MCP endpoint runs with `WithStateful(false)`. Every tool call is independent -- the only shared state is the in-memory client registry (which mirrors what is on disk).

### In-Place iCal/vCard Editing

Calendar and contact updates use a fetch-modify-put pattern: the server fetches the current `.ics` or `.vcf` file, patches specific properties in the raw text, and PUTs it back. This preserves properties and extensions that the server does not understand, avoiding data loss.

### Client-Side Note Search

The `nc_notes_search` tool fetches all notes and filters in-memory. The Notes API does not provide a server-side search endpoint. For large note collections, the Unified Search tool (`nc_search` with provider `notes`) is more efficient as it runs server-side.
