#!/usr/bin/env bash
set -euo pipefail

docker_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd -- "$docker_dir/.."

image=$(docker compose -f "$docker_dir/docker-compose-115.yml" config --format json |
    jq -er '.services["ragflow-cpu"].image')
runtime_image="${RAGFLOW_RUNTIME_IMAGE:-${image%:*}:runtime-1}"
native_libs="${RAGFLOW_NATIVE_LIBS_DIR:-$HOME/ragflow-native-libs}"

if [[ ! -d "$native_libs" ]]; then
    printf '找不到 Go 原生库目录 %s\n' "$native_libs" >&2
    exit 1
fi

docker build --progress=plain \
    --build-arg http_proxy --build-arg https_proxy \
    --build-arg "RAGFLOW_RUNTIME_IMAGE=$runtime_image" \
    --build-context "ragflow-native-libs=$native_libs" \
    -t "$image" .
docker push "$image"
