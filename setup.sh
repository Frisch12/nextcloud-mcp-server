#!/usr/bin/env bash
# Setup script for Nextcloud MCP Server with Claude Code.
# Usage: ./setup.sh
#
# Environment variables:
#   NEXTCLOUD_MCP_PORT  — Host port (default: 8080)
#   NEXTCLOUD_MCP_IMAGE — Docker image (default: build from source)

set -euo pipefail

PORT="${NEXTCLOUD_MCP_PORT:-8080}"
CONTAINER_NAME="nextcloud-mcp"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DATA_DIR="${HOME}/.config/nextcloud-mcp"

echo "Nextcloud MCP Server — Setup"
echo "════════════════════════════"
echo ""

# Check Docker
if ! command -v docker &>/dev/null; then
  echo "Error: Docker is required but not installed."
  echo "Install Docker: https://docs.docker.com/get-docker/"
  exit 1
fi

# Build or pull image
IMAGE="${NEXTCLOUD_MCP_IMAGE:-}"
if [[ -z "${IMAGE}" ]]; then
  echo "Building Docker image from source..."
  docker build -t nextcloud-mcp-server "${SCRIPT_DIR}" -q >/dev/null
  IMAGE="nextcloud-mcp-server"
  echo "  Image built: ${IMAGE}"
else
  echo "Pulling image: ${IMAGE}"
  docker pull "${IMAGE}" -q >/dev/null
  echo "  Image pulled."
fi

# Stop existing container if running
if docker ps -a --format '{{.Names}}' | grep -q "^${CONTAINER_NAME}$"; then
  echo "Stopping existing container..."
  docker stop "${CONTAINER_NAME}" >/dev/null 2>&1 || true
  docker rm "${CONTAINER_NAME}" >/dev/null 2>&1 || true
fi

# Start container
mkdir -p "${DATA_DIR}"
echo "Starting container on port ${PORT}..."
echo "  Config persisted at: ${DATA_DIR}/config.json"
docker run -d \
  --name "${CONTAINER_NAME}" \
  --restart unless-stopped \
  -p "127.0.0.1:${PORT}:8080" \
  -v "${DATA_DIR}:/data" \
  "${IMAGE}" >/dev/null

# Health check
echo "Waiting for health check..."
for i in 1 2 3 4 5; do
  if curl -sf "http://127.0.0.1:${PORT}/health" >/dev/null 2>&1; then
    echo "  Server is healthy."
    break
  fi
  sleep 1
  if [[ "$i" == "5" ]]; then
    echo "  Warning: health check failed. Check: docker logs ${CONTAINER_NAME}"
  fi
done

# Configure Claude Code
CLAUDE_JSON="${HOME}/.claude.json"
echo ""
echo "Configuring Claude Code..."

python3 - "${CLAUDE_JSON}" "${PORT}" << 'PYEOF'
import json, sys, os

path = sys.argv[1]
port = sys.argv[2]

config = {}
if os.path.exists(path):
    with open(path, 'r') as f:
        config = json.load(f)

servers = config.setdefault('mcpServers', {})
url = f"http://127.0.0.1:{port}/mcp"

if servers.get('nextcloud', {}).get('url') == url:
    print("  Already configured in ~/.claude.json")
else:
    servers['nextcloud'] = {"type": "streamable-http", "url": url}
    with open(path, 'w') as f:
        json.dump(config, f, indent=2)
        f.write('\n')
    print(f"  Added nextcloud MCP server to ~/.claude.json (port {port})")
PYEOF

echo ""
echo "════════════════════════════"
echo "Setup complete!"
echo ""
echo "Next steps:"
echo "  1. Configure a Nextcloud instance using the nc_config_add_instance tool"
echo "  2. Restart Claude Code to pick up the MCP server"
echo ""
echo "Server: http://127.0.0.1:${PORT}/mcp"
echo "Health: http://127.0.0.1:${PORT}/health"
echo "Logs:   docker logs ${CONTAINER_NAME}"
