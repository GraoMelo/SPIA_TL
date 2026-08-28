#!/bin/sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$ROOT/deploy/qdrant"

docker compose up -d
docker compose ps
echo "qdrant loopback: http://127.0.0.1:6333"
