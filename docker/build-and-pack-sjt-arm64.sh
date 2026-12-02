#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."

builder="${SJT_ARM64_BUILDER:-sjt-arm64-proxy}"
bundle="${1:-/tmp/zs-ragflow-sjt-arm64-offline}"
image=sjt-arm64/zs-ragflow:v0.1.0-arm64
context="$(mktemp -d)"
container=
archive_part=
cleanup() {
    if [[ -n "$container" ]]; then
        docker rm "$container" >/dev/null || true
    fi
    if [[ -n "$archive_part" ]]; then
        rm -f -- "$archive_part"
    fi
    rm -rf -- "$context"
}
trap cleanup EXIT

resources=(
    deps/cl100k_base.tiktoken
    deps/NotoSansCJKsc-VF.ttf
    deps/huggingface.co/BAAI/bge-m3/sentencepiece.bpe.model
    deps/huggingface.co/BAAI/bge-large-en-v1.5/vocab.txt
    deps/huggingface.co/Qwen/Qwen3-Embedding-0.6B/tokenizer.json
    deps/huggingface.co/intfloat/e5-mistral-7b-instruct/tokenizer.json
    internal/rag/res/deepdoc/{det,layout,rec,tsr}.ort
    internal/rag/res/deepdoc/ocr.res
)
for path in "${resources[@]}"; do
    if [[ ! -s "$path" ]]; then
        printf '缺少构建资源 %s，请先执行 bash docker/dev/prepare.sh。\n' "$path" >&2
        exit 1
    fi
done

assets="$context/assets"
mkdir -p -- "$assets/huggingface.co/InfiniFlow/deepdoc" "$assets/infinity"
cp -a -- deps/{cl100k_base.tiktoken,NotoSansCJKsc-VF.ttf} "$assets/"
for path in "${resources[@]}"; do
    case "$path" in
        deps/huggingface.co/*)
            target="$assets/${path#deps/}"
            mkdir -p -- "${target%/*}"
            cp -a -- "$path" "$target"
            ;;
        internal/rag/res/deepdoc/*)
            cp -a -- "$path" "$assets/huggingface.co/InfiniFlow/deepdoc/"
            ;;
    esac
done
for dictionary in rag opencc wordnet; do
    if [[ ! -d "deps/infinity-resource/$dictionary" ]]; then
        printf '缺少分词字典 %s，请先执行 bash docker/dev/prepare.sh。\n' "$dictionary" >&2
        exit 1
    fi
    cp -a -- "deps/infinity-resource/$dictionary" "$assets/infinity/"
done

# Web assets are built on the x86 host. The Go builder and runtime target ARM64.
# Reuse the production Dockerfile and supply the prepared tokenizer resources locally.
awk '
    /^# Download resource from GitHub to \/usr\/share\/infinity$/ {
        dictionaries++
        skipping = 1
        print "COPY --from=ragflow-assets /infinity/ /usr/share/infinity/resource/\n"
        next
    }
    skipping && /^ARG NGINX_VERSION=/ { skipping = 0 }
    skipping { next }
    /^FROM runner-\$\{TARGETARCH\} AS (web-builder|version)$/ {
        native_stages++
        print "FROM --platform=$BUILDPLATFORM infiniflow/github_action_runner:latest AS " $NF
        next
    }
    {
        mounts += gsub(/from=infiniflow\/ragflow_deps:latest,/, "from=ragflow-assets,")
        print
    }
    END { if (dictionaries != 1 || skipping || native_stages != 2 || !mounts) exit 1 }
' Dockerfile > "$context/Dockerfile" || {
    echo 'Dockerfile 的资源或构建阶段已变更，请核对 ARM64 构建配置。' >&2
    exit 1
}

if ! docker buildx inspect "$builder" >/dev/null 2>&1; then
    builder_options=(--driver docker-container --driver-opt network=host)
    if [[ -n "${http_proxy:-${HTTP_PROXY:-}}" ]]; then
        builder_options+=(--driver-opt "env.HTTP_PROXY=${http_proxy:-$HTTP_PROXY}")
    fi
    if [[ -n "${https_proxy:-${HTTPS_PROXY:-}}" ]]; then
        builder_options+=(--driver-opt "env.HTTPS_PROXY=${https_proxy:-$HTTPS_PROXY}")
    fi
    docker buildx create --name "$builder" "${builder_options[@]}"
fi

docker buildx build --builder "$builder" --platform linux/arm64 --load --progress plain \
    --build-context "ragflow-assets=$assets" \
    --build-arg http_proxy --build-arg https_proxy --build-arg no_proxy \
    --build-arg "GOPROXY=${GOPROXY:-https://proxy.golang.org|https://goproxy.cn|direct}" \
    -f "$context/Dockerfile" -t "$image" .

[[ "$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$image")" == linux/arm64 ]]
docker cp "buildx_buildkit_${builder}0:/usr/bin/buildkit-qemu-aarch64" "$context/qemu-aarch64"
container="$(docker create --platform linux/arm64 --pull never "$image")"
rootfs="$context/rootfs"
mkdir -- "$rootfs"
docker export "$container" | tar --no-same-owner -xf - -C "$rootfs"
test -s "$rootfs/ragflow/zs-rag-web/dist/index.html"
test -s "$rootfs/ragflow/zs-rag-web/dist/settings-content.html"
test -x "$rootfs/usr/sbin/nginx"
test -s "$rootfs/ragflow/internal/rag/res/deepdoc/det.ort"

for mode in api admin ingestor syncer; do
    status=0
    output="$(cd "$rootfs/ragflow" && timeout 60 "$context/qemu-aarch64" -L "$rootfs" \
        ./bin/ragflow_server "--$mode" --help 2>&1)" || status=$?
    if ((status > 1)) || [[ "$output" != *"Usage: ./bin/ragflow_server --$mode [OPTIONS]"* ]]; then
        printf 'ARM64 %s 启动检查失败（%s）\n%s\n' "$mode" "$status" "$output" >&2
        exit 1
    fi
    printf 'ARM64 %s 启动入口检查通过\n' "$mode"
done

mkdir -p -- "$bundle"
timestamp="$(TZ=Asia/Shanghai date '+%Y%m%d_%H%M')"
archive_base="$bundle/zs-ragflow-sjt-arm64-app_${timestamp}"
archive="$archive_base.tar.gz"
archive_part="$(mktemp "$archive.XXXXXX.part")"
docker image save "$image" | gzip -1 > "$archive_part"
gzip -t "$archive_part"
archive_number=1
while ! ln -T -- "$archive_part" "$archive" 2>/dev/null; do
    if [[ ! -e "$archive" && ! -L "$archive" ]]; then
        printf '无法保存 ARM64 应用镜像包 %s\n' "$archive" >&2
        exit 1
    fi
    archive_number=$((archive_number + 1))
    archive="${archive_base}_${archive_number}.tar.gz"
done
rm -- "$archive_part"
archive_part=
printf 'ARM64 应用镜像包已更新 %s\n' "$archive"
