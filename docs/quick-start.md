# Quick Start

Get the Nextcloud MCP server running and connected in under 5 minutes.

## Prerequisites

- Go 1.24+ installed
- A Nextcloud instance you can access
- An app password for your Nextcloud account (create one at Settings > Security > Devices & sessions)

## Steps

### 0. Quick Setup (optional)

Run the setup script to create the config directory and add your first Nextcloud instance interactively:

```bash
./setup.sh
```

Then skip to step 2.

### 1. Build the Server

```bash
git clone <repository-url>
cd nextcloud-mcp-go
go build -ldflags="-s -w" -o nextcloud-mcp .
```

> **Expected result:** A `nextcloud-mcp` binary (~8 MB) in the project directory.

### 2. Start the Server

```bash
./nextcloud-mcp
```

> **Expected result:** Log output: `Nextcloud MCP server listening on http://0.0.0.0:8080`

### 3. Configure Your Nextcloud Instance

Use your MCP client to call the `nc_config_add_instance` tool:

```json
{
  "name": "home",
  "host": "https://cloud.example.com",
  "username": "your-username",
  "password": "your-app-password"
}
```

Or create the config file manually at `~/.config/nextcloud-mcp/config.json`:

```json
{
  "default_instance": "home",
  "instances": {
    "home": {
      "host": "https://cloud.example.com",
      "username": "your-username",
      "password": "your-app-password"
    }
  }
}
```

> **Expected result:** The tool returns `Instance "home" added (host: https://cloud.example.com, user: your-username)`.

### 4. Verify the Connection

Call the `nc_notes_list` tool (or any list tool).

> **Expected result:** A JSON array of your notes (or an empty array if you have no notes).

### 5. Connect Your MCP Client

Add the server to your MCP client configuration.
The MCP endpoint is `POST http://localhost:8080/mcp` using the Streamable HTTP transport.

The server uses `WithStateful(true)`, which means tool registrations are scoped to a session.
Your MCP client must maintain a persistent connection (not reconnect on every request) so that domain tools loaded by a loader stub remain available for subsequent calls.

Example for Claude Code (`.mcp.json`):

```json
{
  "mcpServers": {
    "nextcloud": {
      "type": "streamable-http",
      "url": "http://localhost:8080/mcp"
    }
  }
}
```

## Alternative: Docker

```bash
docker build -t nextcloud-mcp .
docker run -p 8080:8080 -v ~/.config/nextcloud-mcp:/root/.config/nextcloud-mcp nextcloud-mcp
```

## Alternative: Custom Port

```bash
./nextcloud-mcp --port 9090
```

## Self-Signed Certificates

If your Nextcloud instance uses a self-signed TLS certificate, set `insecure: true` on the instance:

```json
{
  "name": "home",
  "host": "https://cloud.local",
  "username": "admin",
  "password": "app-password",
  "insecure": true
}
```

> **Warning:** This disables TLS certificate verification for that instance. Only use for development or internal servers.

## Timezone

Calendar and task tools take datetimes without a zone designator (`2026-08-15T10:00:00`).
They are interpreted in the instance timezone and stored as `TZID`-qualified local
times, so an event requested for 10:00 shows up at 10:00 -- and recurring series keep
their local time across daylight saving changes.

Set it per instance:

```json
{
  "name": "home",
  "host": "https://cloud.example.com",
  "username": "admin",
  "password": "app-password",
  "timezone": "Europe/Berlin"
}
```

Without the field the server falls back to the `TZ` environment variable and finally to
UTC. For the Docker image, `-e TZ=Europe/Berlin` is the simplest way to set it.

## Next Steps

- [Feature Overview](features.md) -- all available tools and what they do
- [Architecture](dev/architecture.md) -- how the server works internally
