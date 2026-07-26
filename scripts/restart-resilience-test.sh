#!/usr/bin/env bash
# End-to-end: drive a real mcp-remote proxy through a server restart, the way
# Claude Desktop does. Feeds JSON-RPC on stdin with a restart in between.
set -uo pipefail
cd "$(dirname "$0")"  # writes its scratch files next to itself

{
  printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"desktop-sim","version":"1"}}}'
  printf '%s\n' '{"jsonrpc":"2.0","method":"notifications/initialized"}'
  sleep 6
  printf '%s\n' '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"nc_deck","arguments":{}}}'
  sleep 4
  printf '%s\n' '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"nc_deck_list_boards","arguments":{}}}'
  sleep 4

  docker restart nextcloud-mcp >/dev/null 2>&1
  until curl -s --max-time 1 http://127.0.0.1:21820/health >/dev/null 2>&1; do sleep 0.3; done
  echo "--- SERVER RESTARTED ---" >&2
  sleep 4

  # Same connection, same session: what a client does after a restart
  printf '%s\n' '{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"nc_deck_list_boards","arguments":{}}}'
  sleep 4
  printf '%s\n' '{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"nc_deck","arguments":{}}}'
  sleep 4
  printf '%s\n' '{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"nc_deck_list_boards","arguments":{}}}'
  sleep 5
} | npx -y mcp-remote http://127.0.0.1:21820/mcp > e2e_out.json 2> e2e_err.log

python3 - <<'PY'
import json
labels = {1:"initialize", 2:"loader nc_deck (vor Neustart)", 3:"list_boards (vor Neustart)",
          4:"list_boards (nach Neustart, ohne Reload)", 5:"loader nc_deck (nach Neustart)",
          6:"list_boards (nach Reload)"}
for line in open('e2e_out.json'):
    line=line.strip()
    if not line: continue
    try: d=json.loads(line)
    except Exception: continue
    i=d.get('id')
    if i not in labels: continue
    if 'error' in d:
        print(f"  {labels[i]:42s} -> FEHLER: {d['error'].get('message','')[:70]}")
    else:
        txt = (d.get('result',{}).get('content') or [{}])[0].get('text','')
        first = txt.strip().splitlines()[0] if txt.strip() else json.dumps(d.get('result'))[:60]
        print(f"  {labels[i]:42s} -> OK: {first[:70]}")
PY
echo "Invalid-session-ID-Fehler im Proxy-Log: $(grep -ci 'Invalid session ID' e2e_err.log)"
