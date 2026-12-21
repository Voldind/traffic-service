#!/usr/bin/env bash
set -euo pipefail

if [[ -z "${INGEST_API_KEY:-}" ]]; then
  echo "ERROR: INGEST_API_KEY is not set (run via 'make demo' or export .env)" >&2
  exit 1
fi

PORT="${HTTP_PORT:-8080}"
URL="http://127.0.0.1:${PORT}/api/v1/ingest"
FILE="testdata/demo.jsonl"

echo "Sending events from ${FILE} to ${URL}..."
line_num=0
while IFS= read -r line || [[ -n "$line" ]]; do
  [[ -z "$line" ]] && continue
  line_num=$((line_num + 1))
  http_code=$(curl -sS -o /tmp/ingest_resp.json -w "%{http_code}" \
    -X POST "$URL" \
    -H "Content-Type: application/json" \
    -H "X-API-Key: ${INGEST_API_KEY}" \
    -d "$line")
  printf "Line %02d -> HTTP %s | %s\n" "$line_num" "$http_code" "$(cat /tmp/ingest_resp.json)"
done < "$FILE"