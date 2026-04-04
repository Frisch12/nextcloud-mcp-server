## Project Overview

Nextcloud MCP server written in Go. Exposes Nextcloud functionality (Notes, Deck, Talk, Calendar, Tasks, Files, Contacts, Search) as MCP tools via HTTP (Streamable HTTP on `/mcp`). Tech stack: Go 1.24, mcp-go v0.46.0, Docker (multi-stage, scratch base).

## Rules & Constraints

- Package structure: `internal/` with domain-based packages (not technical layers).
- `main.go` stays at root (single binary, no `cmd/`).
- `internal/nextcloud/` — client, config, registry (infrastructure).
- `internal/dav/` — WebDAV/CalDAV/CardDAV XML, iCal, vCard helpers.
- `internal/{calendar,files,contacts,notes,deck,talk,search}/` — one package per domain.
- Lazy tool loading: only loader stubs registered at startup; domain tools loaded per-session on demand via `AddSessionTools` + `tools/list_changed`.
- Stateful MCP server (`WithStateful(true)`) required for per-session tool scoping.
- Build: `go build -ldflags="-s -w" -o nextcloud-mcp .`
- Docker: multi-stage build with `golang:1.24-alpine` builder and `scratch` runtime.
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

## Next Steps

- Update docs to reflect restructured project and lazy loading
- Add tests

## Known Issues

- None
