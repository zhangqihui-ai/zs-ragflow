#!/usr/bin/env bash
set -euo pipefail

dry_run=false
case "${1:-}" in
    --dry-run) dry_run=true ;;
    '') ;;
    *) printf 'Usage: %s [--dry-run]\n' "$0" >&2; exit 2 ;;
esac

docker_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
registry="${MIDDLEWARE_REGISTRY:-192.168.252.252:5566/zs}"
registry="${registry%/}"
application_image=zs-ragflow:skip-middleware-mirror

# Resolve only the images enabled by the production Compose configuration.
# Substitute the application image so it is excluded regardless of its release tag.
images=$(RAGFLOW_IMAGE="$application_image" docker compose \
    --env-file "$docker_dir/.env" -f "$docker_dir/docker-compose.yml" config --images)

while IFS= read -r source; do
    if [[ -z "$source" || "$source" == "$application_image" ]]; then
        continue
    fi
    target="$registry/${source##*/}"
    printf '%s -> %s\n' "$source" "$target"
    if [[ "$dry_run" == true || "$source" == "$target" ]]; then
        continue
    fi
    if ! docker image inspect "$source" >/dev/null 2>&1; then
        docker pull "$source"
    fi
    docker tag "$source" "$target"
    docker push "$target"
done < <(printf '%s\n' "$images" | sort -u)
