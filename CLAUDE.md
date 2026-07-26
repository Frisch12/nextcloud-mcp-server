## Project Overview

Nextcloud MCP server written in Go. Exposes Nextcloud functionality (Notes, Deck, Talk, Calendar, Tasks, Files, Contacts, Search) as MCP tools via HTTP (Streamable HTTP on `/mcp`). Tech stack: Go 1.26, mcp-go v0.55.1, Docker (multi-stage, scratch base).

## Rules & Constraints

- Package structure: `internal/` with domain-based packages (not technical layers).
- `main.go` stays at root (single binary, no `cmd/`).
- `internal/nextcloud/` — client, config, registry (infrastructure).
- `internal/dav/` — WebDAV/CalDAV/CardDAV XML, iCal, vCard helpers.
- `internal/{calendar,files,contacts,notes,deck,talk,search}/` — one package per domain.
- Lazy tool loading: only loader stubs registered at startup; domain tools loaded per-session on demand via `AddSessionTools` + `tools/list_changed`.
- Stateful MCP server (`WithStateful(true)`) required for per-session tool scoping.
- Build: `go build -ldflags="-s -w" -o nextcloud-mcp .`
- Docker: multi-stage build with `golang:1.26-alpine` builder and `scratch` runtime.
- The compiled binary `nextcloud-mcp` is gitignored — never commit it.
- Config file (`config.json`) and `.env` are gitignored — never commit secrets.

## Documentation

- `docs/dev/architecture.md` — system design, component overview, data flow, API protocols
- `docs/dev/project-context.md` — conventions, glossary, gotchas, anti-patterns (for AI/new devs)
- `docs/features.md` — complete tool reference with parameters, internals, app requirements
- `docs/quick-start.md` — getting started in 5 minutes

## Current State

- All tool groups implemented across 9 internal packages
- Lazy tool loading: ~10 tools at startup, domains loaded on demand per session
- Stateful HTTP MCP server on port 8080
- Documentation exists but needs update for new structure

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
- **Loader stub names must not collide with loaded tool names** — `registerLoader`
  unregisters its own name after loading, which would delete the tool just added. Hence
  `nc_search_query` rather than `nc_search`.
- The runtime image is `FROM scratch`: `time/tzdata` must stay imported in `main.go` or
  `time.LoadLocation` fails.

## Next Steps

- Update docs to reflect restructured project and lazy loading
- Extend unit tests beyond `internal/dav` and `internal/nextcloud`

## Known Issues

- None
