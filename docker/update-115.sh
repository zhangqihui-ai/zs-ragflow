#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
compose=(docker compose -f docker-compose-115.yml)
service=ragflow-cpu

"${compose[@]}" pull "$service"
"${compose[@]}" up -d --no-deps --force-recreate "$service"
"${compose[@]}" ps "$service"
