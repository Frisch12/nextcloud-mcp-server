## Project Overview

Nextcloud MCP server written in Go. Exposes Nextcloud functionality (Notes, Deck, Talk, Calendar, Tasks, Files, Contacts, Search) as MCP tools via HTTP (Streamable HTTP on `/mcp`). Tech stack: Go 1.26, mcp-go v0.55.1, Docker (multi-stage, scratch base).

## Rules & Constraints

- Package structure: `internal/` with domain-based packages (not technical layers).
- `main.go` stays at root (single binary, no `cmd/`).
- `internal/nextcloud/` — client, config, registry (infrastructure).
- `internal/dav/` — WebDAV/CalDAV/CardDAV XML, iCal, vCard helpers.
- `internal/bulk/` — list arguments, path-safety checks and the per-item report the bulk tools share.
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

- All tool groups implemented across 10 internal packages
- All 84 tools registered globally and always listed (lazy loading removed 2026-08-09)
- Stateful HTTP MCP server on port 8080
- CRUD tool groups are bundled behind an `action` parameter (`nc_deck_card_comments`,
  `nc_deck_card_attachments`, `nc_files_shares`) — every tool definition costs context in
  every client's `tools/list`, so four actions share one tool instead of four
- Bulk tools follow the same shape (`nc_deck_bulk_cards`, `nc_tasks_bulk`, `nc_notes_bulk`,
  `nc_files_bulk`): one `action`, one ID list, a server-side loop. `internal/bulk` holds the
  shared list parsing, the path-safety checks and the per-item report. Best effort — a failing
  item is reported, not fatal — and at most 100 items per call. The domain handlers call the
  same core functions as the single-item tools, so behaviour cannot drift apart
- `e2e/` holds a build-tagged live test suite (`go test -tags e2e ./e2e/`) that drives the
  real tool handlers against the configured instance

## API Gotchas (verified against Nextcloud 33.0.5)

- **Talk versions endpoints per resource:** conversations are `api/v4`, chat is `api/v1`.
  Calling `/chat` on v4 answers OCS 998, not 404.
- **WebDAV SEARCH only works on `/remote.php/dav/`**, not `/remote.php/webdav`; scope
  hrefs are then `/files/{username}/...`. The wrong endpoint answers HTTP 501.
- **Deck card reorder needs the _target_ stack in the URL path.** The handler takes
  `$stackId` and Nextcloud lets the URL segment win over the request body, so passing the
  source stack answers 200 while the card never moves. Deck's OCS routes (which omit the
  stack) are not available on this instance.
- **Deck's REST API cannot set the card done flag.** `CardApiController::update()` has no
  `done` parameter; the flag lives only on the internal routes
  `PUT /index.php/apps/deck/cards/{id}/done|undone`, which take the card ID alone.
- **Internal app routes are reachable with the `OCS-APIRequest` header.** They are not
  CSRF-exempt, but `Request::passesCSRFCheck()` (server, `AppFramework/Http/Request.php`)
  returns true as soon as that header is present, before it looks for a token. That is
  what `Client.DoAppJSON` sends; without it these routes answer HTTP 412.
- **Deck attachments need API v1.1 and a `data` field.** v1.0 filters `type=file` out of
  the listing and its routes carry no type segment. The upload is `multipart/form-data`
  with `type`, `data` (the file name) and the file under `file` — `data` looks redundant
  next to the upload, but `create(int $cardId, string $type, ?string $data)` has no
  default on the nullable parameter, so PHP treats it as required and the dispatcher
  answers a missing one with an empty HTTP 400.
- **Deck card comments live on OCS routes**, not under `/api/v1.0`:
  `/ocs/v2.php/apps/deck/api/v1.0/cards/{cardId}/comments`.
- **Calendar deletion is a soft delete too.** The calendar leaves the listing but stays in
  Nextcloud's calendar trash, and its URI stays taken: `MKCALENDAR` on the same name answers
  HTTP 405. Tests that create a calendar have to use a fresh name per run (`e2e` appends a
  timestamp); purging the trash is not exposed by these tools.
- **Deck board deletion is a soft delete** — `deletedAt` is set, the board stays in the
  API listing but answers 403 on access. Filter it out; permanent removal is not exposed
  via the API.
- **Calendar times are stored as `TZID`-qualified local values plus a VTIMEZONE block.**
  Plain UTC denotes the same instant but Nextcloud's search results render it without
  zone conversion, and recurring series drift across DST boundaries.
- **A `calendar-query` with `<cal:expand>` must never feed a write.** The expanded
  response has RRULE stripped and VTIMEZONE dropped, so writing it back turns a series
  into a pile of single events. Use the query to find the objects, then GET each href and
  patch the stored form (`bulkOperations` in events.go does this).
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

- **Talk is the largest remaining gap.** Only conversations, chat messages and adding a
  participant are covered. Missing: participant listing/removal, moderator roles,
  reactions, polls, read markers, message search, conversation settings (description,
  password, lobby), sharing a file into a chat, call control.
- Smaller known gaps: Notes settings (`GET/PUT /settings`), Deck board ACL/sharing and
  board update, calendar sharing and subscriptions, task subtasks (`RELATED-TO`),
  contact groups and address book deletion, Files trashbin/versions/tags.
- Extend unit tests to `internal/calendar`, `internal/notes`, `internal/talk`,
  `internal/search`

## Known Issues

- None
