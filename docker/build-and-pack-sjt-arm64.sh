#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."

# Normal builds reuse local OCI images. Set SJT_REFRESH_DEPS=1 to refresh
# upstream base tags, or SJT_PREPARE_ONLY=1 to populate dependencies only.
command -v jq >/dev/null || { echo '请先安装 jq 以读取离线镜像索引。' >&2; exit 1; }
staging=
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
    if [[ -n "${staging:-}" ]]; then rm -rf -- "$staging"; fi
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
    /^FROM runner-\$\{TARGETARCH\} AS (web-deps|version)$/ {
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
# Store OCI layouts outside BuildKit's garbage-collected layer cache.
cache="${SJT_ARM64_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/zs-ragflow/sjt-arm64}"
mkdir -p -- "$cache"
cache="$(realpath "$cache")"
exec 9>"$cache/build.lock"
flock 9
staging="$(mktemp -d "$cache/.prepare.XXXXXXXX")"
build=(docker buildx build --builder "$builder" --platform linux/arm64 --progress plain)
prepare_layout() {
    local target=$1 key=$2 platform=$3
    local dest="$cache/$target"
    if [[ -s "$dest/index.json" && -f "$dest/key" && "$(cat "$dest/key")" == "$key" && ${SJT_REFRESH_DEPS:-0} != 1 ]]; then
        echo "复用本地依赖 $target"
        return
    fi
    echo "准备离线依赖 $target"
    docker buildx build --builder "$builder" --platform "$platform" --progress plain \
        --build-context "ragflow-assets=$assets" \
        --build-arg http_proxy --build-arg https_proxy --build-arg no_proxy \
        --build-arg "GOPROXY=${GOPROXY:-https://proxy.golang.org|https://goproxy.cn|direct}" \
        --target "$target" --output "type=oci,tar=false,dest=$staging/$target" \
        -f "$context/Dockerfile" .
    printf '%s\n' "$key" > "$staging/$target/key"
    if [[ -d "$dest" ]]; then
        mv "$dest" "$staging/previous-$target"
    fi
    mv "$staging/$target" "$dest"
}

cat >> "$context/Dockerfile" <<'EOF'

# Depend on a successful server build before snapshotting the warm Go caches.
FROM go-deps AS go-offline
RUN --mount=type=bind,from=go-builder,source=/release,target=/built \
    --mount=type=cache,id=ragflow_gomod,target=/modules,sharing=locked \
    --mount=type=cache,id=ragflow_gobuild,target=/compiled \
    test -x /built/ragflow/bin/ragflow_server && \
    mkdir -p "$GOMODCACHE" "$GOCACHE" && \
    cp -a /modules/. "$GOMODCACHE/" && cp -a /compiled/. "$GOCACHE/"
EOF

fingerprint() {
    tar --sort=name --mtime=@0 --owner=0 --group=0 -cf - "$@" | sha256sum | cut -d' ' -f1
}
runtime_key="$(fingerprint -C "$context" Dockerfile -C assets .)"
web_key="$(fingerprint Dockerfile web/package.json web/package-lock.json web/.npmrc zs-rag-web/package{,-lock}.json)"
go_key="$(fingerprint --exclude='cpp/build' --exclude='cpp/cmake-build-*' Dockerfile build.sh go.mod go.sum internal/binding/cpp)"
prepare_layout go-offline "$go_key" linux/arm64
prepare_layout web-deps "$web_key" linux/amd64
prepare_layout base "$runtime_key" linux/arm64
if [[ ${SJT_PREPARE_ONLY:-0} == 1 ]]; then exit 0; fi
# A local OCI context bypasses registry resolution, even after BuildKit GC.
layout() {
    local dir="$cache/$1" digest
    digest="$(jq -er '.manifests[0].digest' "$dir/index.json")" || return 1
    printf 'oci-layout://%s@%s' "$dir" "$digest"
}

# Keep the last successful output of each compiler independently of Docker GC.
compile_release() {
    local name=$1 key=$2 platform=$3 deps=$4
    local dest="$cache/$name"
    if [[ -f "$dest/key" && "$(cat "$dest/key")" == "$key" && -d "$dest/release" && ${SJT_REFRESH_DEPS:-0} != 1 ]]; then
        echo "复用已编译产物 $name"
        return
    fi
    local layout_url
    layout_url="$(layout "$deps")"
    docker buildx build --builder "$builder" --platform "$platform" --network none \
        --progress plain --build-context "offline-deps=$layout_url" \
        --output "type=local,dest=$staging/$name/release" -f "$context/$name" .
    printf '%s\n' "$key" > "$staging/$name/key"
    if [[ -d "$dest" ]]; then
        mv "$dest" "$staging/previous-$name"
    fi
    mv "$staging/$name" "$dest"
}

# Reuse the production source and build instructions, without networked stages.
{
    echo 'FROM offline-deps AS web-builder'
    sed -n '/^COPY web web$/,/^# Stamp the release/p' Dockerfile
    echo 'FROM scratch'
    echo 'COPY --from=web-builder /release/ /'
} > "$context/web"
{
    echo 'FROM offline-deps AS go-builder'
    echo 'ENV GOPROXY=off'
    sed -n '/^COPY internal internal$/,/^ARG ORT_VERSION=/p' Dockerfile
    echo "RUN --mount=type=cache,id=sjt-go-$go_key,from=offline-deps,source=/root/.cache/gobuild,target=/root/.cache/gobuild ./build.sh --go-server"
    sed -n '/^RUN install -D .*ragflow_server/,/^$/p' Dockerfile
    echo 'FROM scratch'
    echo 'COPY --from=go-builder /release/ /'
} > "$context/server"

web_source="$(fingerprint --exclude=node_modules --exclude=dist --exclude=zs-rag-web/reference web zs-rag-web docs/references/http_api_reference.md)"
go_source="$(fingerprint --exclude=internal/rag/res/deepdoc --exclude='cpp/build' --exclude='cpp/cmake-build-*' internal cmd)"
compile_release web "$web_key-$web_source" linux/amd64 web-deps &
web_pid=$!
compile_release server "$go_key-$go_source" linux/arm64 go-offline &
server_pid=$!
failed=0
wait "$web_pid" || failed=1
wait "$server_pid" || failed=1
if ((failed)); then exit 1; fi

mkdir -p "$context/version/release/ragflow"
git describe --tags --match='v*' --first-parent --always > "$context/version/release/ragflow/VERSION"
{
    echo 'FROM offline-runtime AS production'
    sed '1,/^FROM .* AS production$/d' Dockerfile
} > "$context/production"
runtime_url="$(layout base)"
"${build[@]}" --load --network none --build-context "offline-runtime=$runtime_url" \
    --build-context "version=$context/version" --build-context "go-builder=$cache/server" \
    --build-context "web-builder=$cache/web" -f "$context/production" -t "$image" .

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
compressor=gzip
if command -v pigz >/dev/null; then compressor=pigz; fi
docker image save "$image" | "$compressor" -1 > "$archive_part"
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
