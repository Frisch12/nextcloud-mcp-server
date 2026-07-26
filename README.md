# Nextcloud MCP Server

A Model Context Protocol (MCP) server that exposes Nextcloud functionality as tools for AI assistants.
Written in Go for minimal resource usage (~8 MB Docker image on scratch).

## Features

- **Notes** -- create, read, update, delete, search, append
- **Deck** -- boards, stacks, cards, labels, user assignments
- **Talk** -- conversations, messages, participants
- **Calendar** -- events, meetings, availability, bulk operations
- **Tasks** -- VTODO-based task management
- **Files** -- WebDAV file operations, search, favorites
- **Contacts** -- address books, vCard contacts
- **Search** -- Unified Search across all Nextcloud providers
- **Multi-Instance** -- manage multiple Nextcloud servers with named configs

## Prerequisites

- Go 1.24+ (for building from source)
- A Nextcloud instance with an app password
- Docker (optional, for containerized deployment)

## Quick Start

### 0. Quick Setup (optional)

```bash
./setup.sh
```

This script creates the config directory and walks you through adding your first Nextcloud instance.

### 1. Build

```bash
go build -ldflags="-s -w" -o nextcloud-mcp .
```

### 2. Run

```bash
./nextcloud-mcp
```

The server starts on `http://0.0.0.0:8080` with the MCP endpoint at `POST /mcp`.

### 3. Configure a Nextcloud Instance

Use the `nc_config_add_instance` tool (via your MCP client) or create the config file manually:

```json
{
  "default_instance": "home",
  "instances": {
    "home": {
      "host": "https://cloud.example.com",
      "username": "your-user",
      "password": "your-app-password"
    }
  }
}
```

Config location: `~/.config/nextcloud-mcp/config.json` (override with `NEXTCLOUD_MCP_CONFIG` env var).

### Docker

```bash
docker build -t nextcloud-mcp .
docker run -p 8080:8080 -v ~/.config/nextcloud-mcp:/data nextcloud-mcp
```

The container stores config at `/data/config.json`. Mount a host directory to persist it across upgrades.

## Configuration

| Option | Default | Description |
|--------|---------|-------------|
| `--port` | `8080` | HTTP listen port |
| `NEXTCLOUD_MCP_CONFIG` | `~/.config/nextcloud-mcp/config.json` | Config file path |

### Instance Config Fields

| Field | Required | Description |
|-------|----------|-------------|
| `host` | Yes | Nextcloud URL (e.g., `https://cloud.example.com`) |
| `username` | Yes | Nextcloud username |
| `password` | Yes | App password (not the account password) |
| `insecure` | No | Skip TLS verification for self-signed certs |
| `timezone` | No | IANA timezone (e.g. `Europe/Berlin`) that calendar times are interpreted in. Defaults to `$TZ`, then UTC |

## MCP Tools

The server exposes 76 tools across 9 domains.
Every tool accepts an optional `instance` parameter to target a specific Nextcloud instance (defaults to the configured default).

| Domain | Tools | Nextcloud API |
|--------|-------|---------------|
| Config | 4 | Local config file |
| Notes | 8 | Notes REST API |
| Deck | 25 | Deck REST API |
| Talk | 8 | OCS Spreed API v4 |
| Calendar | 10 | CalDAV |
| Tasks | 4 | CalDAV (VTODO) |
| Files | 8 | WebDAV |
| Contacts | 6 | CardDAV |
| Search | 3 | OCS Unified Search |

### Lazy Tool Loading

Only 11 tools are visible when the server starts: the 4 config tools plus 7 domain loader stubs (one per domain).
To access the tools for a domain, call the corresponding loader stub (e.g., `nc_notes`, `nc_deck`, `nc_files`).
The loader registers the full set of domain tools into the current session and removes itself.

This design requires a **stateful MCP connection** (`WithStateful(true)` on the server side).
Configure your MCP client to use a persistent session so tool registrations survive across calls.

See [docs/features.md](docs/features.md) for a complete tool reference with parameters, internals, and app requirements.

## Endpoints

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/mcp` | MCP Streamable HTTP endpoint |
| `GET` | `/health` | Health check (returns `{"status": "ok"}`) |

## Architecture

See [docs/dev/architecture.md](docs/dev/architecture.md) for the system design and component overview.

## Tech Stack

| Component | Version |
|-----------|---------|
| Go | 1.24 |
| mcp-go | v0.46.0 |
| Docker base | scratch |

## License

See LICENSE file.
