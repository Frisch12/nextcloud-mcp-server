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
docker run -p 8080:8080 -v ~/.config/nextcloud-mcp:/root/.config/nextcloud-mcp nextcloud-mcp
```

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

## MCP Tools

The server exposes approximately 60 tools across 9 domains.
Every tool accepts an optional `instance` parameter to target a specific Nextcloud instance (defaults to the configured default).

| Domain | Tools | Nextcloud API |
|--------|-------|---------------|
| Config | 4 | Local config file |
| Notes | 8 | Notes REST API |
| Deck | 22 | Deck REST API |
| Talk | 8 | OCS Spreed API v4 |
| Calendar | 11 | CalDAV |
| Tasks | 4 | CalDAV (VTODO) |
| Files | 11 | WebDAV |
| Contacts | 6 | CardDAV |
| Search | 3 | OCS Unified Search |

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
