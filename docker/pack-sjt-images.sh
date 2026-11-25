#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 ]]; then
    printf '用法：bash %s 输出目录\n' "$0" >&2
    exit 2
fi

docker_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
mkdir -p -- "$1"
output_dir="$(cd -- "$1" && pwd)"
compose_file="$docker_dir/docker-compose-sjt.yml"
env_file="$output_dir/.env.sjt"
archive="$output_dir/zs-ragflow-sjt-images.tar.gz"

umask 077
if [[ ! -e "$env_file" ]]; then
    {
        printf 'SJT_BIND_IP=0.0.0.0\nSJT_WEB_PORT=9223\n'
        printf 'SJT_PLATFORM=%s\n' "${SJT_PLATFORM:-linux/amd64}"
        printf 'SJT_IMAGE_PREFIX=%s\n' "${SJT_IMAGE_PREFIX:-192.168.252.252:5566/zs}"
        printf 'SJT_APP_TAG=%s\n' "${SJT_APP_TAG:-v0.1.0}"
        for name in MYSQL ELASTIC MINIO REDIS ADMIN; do
            password="$(od -An -N24 -tx1 /dev/urandom | tr -d '[:space:]')"
            printf 'SJT_%s_PASSWORD=%s\n' "$name" "$password"
        done
    } > "$env_file"
fi

# Exported SJT variables must not override the copied env file during packaging.
for name in ${!SJT_@}; do
    unset "$name"
done

compose=(docker compose --env-file "$env_file" -f "$compose_file")
image_list="$("${compose[@]}" config --images)"
mapfile -t images <<< "$image_list"
platforms="$("${compose[@]}" config --format json | jq -er '[.services[].platform] | unique | if length == 1 then .[0] else error("expected one platform") end')"

for image in "${images[@]}"; do
    if ! image_platform="$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$image")"; then
        printf '本机缺少镜像 %s。请先准备该镜像，再重新打包。\n' "$image" >&2
        exit 1
    fi
    if [[ "$image_platform" != "$platforms" ]]; then
        printf '镜像 %s 的架构为 %s，部署配置要求 %s。\n' "$image" "$image_platform" "$platforms" >&2
        exit 1
    fi
done

install -m 0644 -- "$compose_file" "$docker_dir/kvrocks-entrypoint.sh" "$output_dir/"
temporary_archive="$(mktemp "$archive.XXXXXX")"
trap 'rm -f -- "$temporary_archive"' EXIT
printf '正在打包 %s 个镜像（%s）\n' "${#images[@]}" "$platforms"
printf '  %s\n' "${images[@]}"
docker image save "${images[@]}" | gzip -1 > "$temporary_archive"
mv -f -- "$temporary_archive" "$archive"
printf '离线部署文件已准备到 %s\n' "$output_dir"
