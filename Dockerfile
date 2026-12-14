# syntax=docker/dockerfile:1
ARG TARGETARCH
# Publish the base target separately and pass its image reference to reuse it.
ARG RAGFLOW_RUNTIME_IMAGE=base

# Multi-arch runner base images. The amd64 build reuses the published
# infiniflow/github_action_runner:latest; the arm64 build uses
# myfbee/github-runner:arm64 (built from the github-runner-dockerfile for
# linux/arm64). Selecting via TARGETARCH lets a single Dockerfile build natively
# on either platform (or as one multi-arch image with
# --platform linux/amd64,linux/arm64). BuildKit only resolves the alias stage
# that matches the target platform, so a single-arch build never requires both
# runner images to be present.
FROM infiniflow/github_action_runner:latest      AS runner-amd64
FROM infiniflow/github_action_runner:latest-arm64 AS runner-arm64

# base stage
FROM ubuntu:24.04 AS base
USER root
SHELL ["/bin/bash", "-c"]

ARG NEED_MIRROR=0

#Optional parameter
#If set NEED_MIRROR=1, and set GITEE_TOKEN="xxxxx" , donwload source from gitee.
#If don't set GITEE_TOKEN , download from github
ARG GITEE_TOKEN

WORKDIR /ragflow

# copy models downloaded via download_deps.py
# layout.laws/manual/paper.onnx are byte-identical to layout.onnx, so we
# exclude them from the tar extract and symlink them to layout.onnx instead,
# saving ~219MB in the image.
RUN mkdir -p /ragflow/internal/rag/res/deepdoc /root/.ragflow
RUN --mount=type=bind,from=infiniflow/ragflow_deps:latest,source=/huggingface.co,target=/huggingface.co \
    tar --exclude='.*' \
        --exclude='layout.laws.onnx' \
        --exclude='layout.manual.onnx' \
        --exclude='layout.paper.onnx' \
        --exclude='layout.onnx' \
        --exclude='det.onnx' \
        --exclude='rec.onnx' \
        --exclude='tsr.onnx' \
        --exclude='layout.laws.ort' \
        --exclude='layout.manual.ort' \
        --exclude='layout.paper.ort' \
        -cf - \
        /huggingface.co/InfiniFlow/deepdoc \
        | tar -xf - --strip-components=3 -C /ragflow/internal/rag/res/deepdoc && \
    #ln -s layout.onnx /ragflow/internal/rag/res/deepdoc/layout.laws.onnx && \
    #ln -s layout.onnx /ragflow/internal/rag/res/deepdoc/layout.manual.onnx && \
    #ln -s layout.onnx /ragflow/internal/rag/res/deepdoc/layout.paper.onnx
    ln -s layout.ort /ragflow/internal/rag/res/deepdoc/layout.laws.ort && \
    ln -s layout.ort /ragflow/internal/rag/res/deepdoc/layout.manual.ort && \
    ln -s layout.ort /ragflow/internal/rag/res/deepdoc/layout.paper.ort

# Copy the cl100k_base BPE table used by the Go tokenizer (tiktoken-go
# cl100k_base). The deps image ships it at its root; the Go image previously
# mounted only /huggingface.co and omitted this file, so NumTokensFromString
# silently returned 0. localBpeLoader resolves it from <workdir>/deps/,
# so dropping it here makes the table load offline at startup (see
# InitCL100KEncoder fail-fast guard).
RUN --mount=type=bind,from=infiniflow/ragflow_deps:latest,source=/cl100k_base.tiktoken,target=/tmp/cl100k_base.tiktoken \
    mkdir -p /ragflow/deps && \
    cp /tmp/cl100k_base.tiktoken /ragflow/deps/cl100k_base.tiktoken

# Embedding tokenizer assets for the Go counters (internal/tokenizer). Same story as
# the cl100k table above: the deps image carries them and the Go image has to put them
# where the loaders search (<workdir>/deps/huggingface.co/<repo>/<file>). A
# missing asset FAILS THE BUILD here rather than shipping an image where every tagged
# model silently counts with the calibrated cl100k estimate. The tokenizer.json files
# that exist only as cross-check oracles are deliberately not shipped.
RUN --mount=type=bind,from=infiniflow/ragflow_deps:latest,source=/huggingface.co,target=/huggingface.co \
    for asset in \
        BAAI/bge-m3/sentencepiece.bpe.model \
        BAAI/bge-large-en-v1.5/vocab.txt \
        Qwen/Qwen3-Embedding-0.6B/tokenizer.json \
        intfloat/e5-mistral-7b-instruct/tokenizer.json ; do \
        if [ -f "/huggingface.co/$asset" ]; then \
            mkdir -p "/ragflow/deps/huggingface.co/$(dirname "$asset")" && \
            cp "/huggingface.co/$asset" "/ragflow/deps/huggingface.co/$asset" ; \
        else \
            echo "ERROR: tokenizer asset $asset is missing from the infiniflow/ragflow_deps image; this image would count with the calibrated estimate instead of the model's own tokenizer" >&2 ; \
            exit 1 ; \
        fi ; \
    done

ENV DEBIAN_FRONTEND=noninteractive

# The Noto Sans CJK SC font is now pre-baked into infiniflow/ragflow_deps:latest
# (downloaded + verified by deps/download_deps.py) instead of being curl'd from
# GitHub at main-image build time. gopdf reads it at runtime from
# /usr/local/share/fonts/truetype/noto/NotoSansCJKsc-VF.ttf (pdf_writer.go).
RUN --mount=type=bind,from=infiniflow/ragflow_deps:latest,source=/NotoSansCJKsc-VF.ttf,target=/tmp/NotoSansCJKsc-VF.ttf \
    mkdir -p /usr/local/share/fonts/truetype/noto && \
    cp /tmp/NotoSansCJKsc-VF.ttf /usr/local/share/fonts/truetype/noto/NotoSansCJKsc-VF.ttf

# Setup apt
RUN --mount=type=cache,id=ragflow_apt,target=/var/cache/apt,sharing=locked \
    if [ "$NEED_MIRROR" == "1" ]; then \
        # CI runners may inject a proxy whose TLS certificate is not trusted inside
        # the fresh Ubuntu base image yet. Keep the Ubuntu mirror on HTTP here so
        # the mirror switch remains usable before the full CA store is available.
        sed -i 's|http://archive.ubuntu.com/ubuntu|http://mirrors.aliyun.com/ubuntu|g' /etc/apt/sources.list.d/ubuntu.sources; \
        sed -i 's|http://security.ubuntu.com/ubuntu|http://mirrors.aliyun.com/ubuntu|g' /etc/apt/sources.list.d/ubuntu.sources; \
    fi; \
    rm -f /etc/apt/apt.conf.d/docker-clean && \
    echo 'Binary::apt::APT::Keep-Downloaded-Packages "true";' > /etc/apt/apt.conf.d/keep-cache && \
    chmod 1777 /tmp && \
    apt update && \
    apt --no-install-recommends install -y ca-certificates curl vim unzip iproute2 fonts-dejavu fontconfig && \
    fc-cache -f && \
    rm -rf /var/lib/apt/lists/* && apt-get clean

# Download resource from GitHub to /usr/share/infinity
# Ship only the directories required by the runtime tokenizer:
#   rag     - base analyzer dictionaries (mandatory)
#   opencc  - Traditional/Simplified Chinese conversion
#   wordnet - WordNet resources
RUN --mount=type=cache,id=ragflow_apt,target=/var/cache/apt,sharing=locked \
    apt-get update && \
    apt-get install -y --no-install-recommends git && \
    mkdir -p /usr/share/infinity/resource && \
    resource_url=https://github.com/infiniflow/resource.git && \
    if [ "$NEED_MIRROR" = "1" ] && [ -n "$GITEE_TOKEN" ]; then \
        resource_url="https://oauth2:${GITEE_TOKEN}@gitee.com/infiniflow/resource"; \
    fi && \
    for attempt in 1 2 3; do \
        rm -rf /tmp/resource && \
        git -c http.version=HTTP/1.1 clone --depth 1 --single-branch "$resource_url" /tmp/resource && break; \
        if [ "$attempt" = "3" ]; then exit 1; fi; \
        echo "Resource download attempt $attempt failed, retrying in 5s" >&2; \
        sleep 5; \
    done && \
    cp -r /tmp/resource/{rag,opencc,wordnet} /usr/share/infinity/resource/ && \
    rm -rf /tmp/resource && \
    apt-get purge -y git && \
    apt-get autoremove -y && \
    rm -rf /var/lib/apt/lists/* && apt-get clean

ARG NGINX_VERSION=1.31.3-1~noble
RUN --mount=type=cache,id=ragflow_apt,target=/var/cache/apt,sharing=locked \
    apt -o Acquire::Retries=5 update && \
    apt -o Acquire::Retries=5 install -y --no-install-recommends gnupg && \
    mkdir -p /etc/apt/keyrings && \
    curl --retry 5 --retry-delay 2 --retry-all-errors -fsSL https://nginx.org/keys/nginx_signing.key | gpg --dearmor -o /etc/apt/keyrings/nginx-archive-keyring.gpg && \
    echo "deb [signed-by=/etc/apt/keyrings/nginx-archive-keyring.gpg] https://nginx.org/packages/mainline/ubuntu/ noble nginx" > /etc/apt/sources.list.d/nginx.list && \
    apt -o Acquire::Retries=5 update && \
    apt -o Acquire::Retries=5 install -y --no-install-recommends nginx=${NGINX_VERSION} && \
    apt-mark hold nginx && \
    apt-get purge -y gnupg && \
    apt-get autoremove -y && \
    rm -rf /var/lib/apt/lists/* && apt-get clean && \
    mkdir -p /etc/nginx/conf.d /var/log/nginx && \
    rm -f /etc/nginx/sites-enabled/default


# ── web-builder stage ──

FROM runner-${TARGETARCH} AS web-deps
USER root

WORKDIR /ragflow


# Install frontend dependencies — depends only on package manifests so
# web source / docs changes don't invalidate this layer.
COPY web/package.json web/package-lock.json web/.npmrc ./web/
RUN --mount=type=cache,id=ragflow_npm,target=/root/.npm,sharing=locked \
    cd web && NODE_OPTIONS="--max-old-space-size=8192" npm install
COPY zs-rag-web/package.json zs-rag-web/package-lock.json ./zs-rag-web/
RUN --mount=type=cache,id=ragflow_npm,target=/root/.npm,sharing=locked \
    cd zs-rag-web && npm ci --no-audit --no-fund

FROM web-deps AS web-builder

# The new frontend imports shared components and assets from web/.
COPY web web
COPY docs/references/http_api_reference.md docs/references/http_api_reference.md
COPY zs-rag-web zs-rag-web
RUN --mount=type=cache,id=ragflow_zs_rag_web_tsc,target=/ragflow/zs-rag-web/node_modules/.cache/ragflow-tsc,sharing=locked \
    cd zs-rag-web && NODE_OPTIONS="--max-old-space-size=8192" npm run build
RUN mkdir -p /release/ragflow/zs-rag-web && \
    cp -a /ragflow/zs-rag-web/dist /release/ragflow/zs-rag-web/ && \
    touch -d @0 /release /release/ragflow /release/ragflow/zs-rag-web

# Stamp the release independently of the Go and frontend builds.
FROM runner-${TARGETARCH} AS version
USER root
WORKDIR /ragflow
RUN --mount=type=bind,source=.git,target=/ragflow/.git \
    version_info=$(git -c safe.directory=/ragflow describe --tags --match='v*' --first-parent --always) && \
    mkdir -p /release/ragflow && \
    printf '%s\n' "$version_info" > /release/ragflow/VERSION && \
    touch -d @0 /release /release/ragflow /release/ragflow/VERSION



# Optional BuildKit context: --build-context ragflow-native-libs=/path/to/ragflow-native-libs
FROM runner-${TARGETARCH} AS ragflow-native-libs

# ── go-builder stage ──
FROM runner-${TARGETARCH} AS go-deps
USER root
SHELL ["/bin/bash", "-c"]
WORKDIR /ragflow

# Pin GOMODCACHE/GOCACHE to the BuildKit cache-mount paths for the whole stage.
# Without this, the `GOMODCACHE=... GOCACHE=...` prefix on the RUN lines below only
# applies to the command before `&&`, so the Go build (the command after `&&`)
# falls back to the default /root/go/pkg/mod and re-downloads every module that
# `go mod download` already fetched. Exporting them as ENV makes every go command in
# this stage — including the `go build` inside build.sh — share the same persistent
# cache mount, so the download happens once and is reused across builds (the CI
# runner shares the host Docker daemon, so the mount persists across jobs/replicas).
ENV GOMODCACHE=/root/.cache/gomod GOCACHE=/root/.cache/gobuild

# GOPROXY is overridable via --build-arg. CI passes a proxy that is reliable
# from GitHub runners (e.g. proxy.golang.org); the default keeps goproxy.cn
# first for developers behind the GFW. Both `go mod download` below and the
# `go build` inside build.sh inherit this ENV.
ARG GOPROXY
ENV GOPROXY="${GOPROXY:-https://goproxy.cn|https://proxy.golang.org|direct}"

# Cache Go modules BEFORE copying source (mirrors the Dockerfile_ci fix):
# copy only the manifests, download the full module graph into a persistent
# BuildKit cache mount, then bring in source. GOMODCACHE/GOCACHE are pinned to the
# mounted paths so `go mod download` and `build.sh --go` share the same cache and
# dependencies are never re-fetched when only source changes.
COPY go.mod go.sum ./
RUN --mount=type=bind,from=ragflow-native-libs,target=/mnt/native-libs \
    if [ -d /mnt/native-libs/office_oxide ]; then \
        mkdir -p /opt/ragflow-native-libs; \
        for dep in office_oxide pdfium-static pdf_oxide onnxruntime; do \
            test -d "/mnt/native-libs/$dep" && \
            cp -a "/mnt/native-libs/$dep" /opt/ragflow-native-libs/ || exit 1; \
        done; \
    fi

# Match the development toolchain's LLD selection for the native Go binary.
RUN linker=$(command -v ld.lld-20 || command -v ld.lld) && \
    "$linker" --version | grep -Eq 'LLD (2[0-9]|[3-9][0-9])\.' && \
    mkdir -p /opt/ragflow-toolchain && \
    ln -s "$linker" /opt/ragflow-toolchain/ld.lld
ENV PATH="/opt/ragflow-toolchain:${PATH}"

# Retry the module download: Go module proxies occasionally drop the HTTP/2
# connection (GOAWAY) mid-transfer, which is transient and recovers on retry.
# Exit nonzero if all attempts fail, so the build fails fast instead of
# continuing with an incomplete module cache (which would surface later in
# build.sh as a confusing missing-dependency error).
RUN --mount=type=cache,id=ragflow_gomod,target=/root/.cache/gomod,sharing=locked \
    --mount=type=cache,id=ragflow_gobuild,target=/root/.cache/gobuild \
    ok=0; \
    for i in 1 2 3 4 5; do \
      if go mod download; then ok=1; break; fi; \
      echo "go mod download attempt $i failed, retrying in 5s" >&2; \
      [ "$i" -lt 5 ] && sleep 5; \
    done; \
    if [ "$ok" -ne 1 ]; then echo "go mod download failed after 5 attempts" >&2; exit 1; fi

COPY build.sh ./
COPY internal/binding/cpp internal/binding/cpp
RUN git config --global safe.directory "*" && ./build.sh --cpp

FROM go-deps AS go-builder
COPY internal internal
COPY cmd cmd
COPY Dockerfile ./

# ONNX Runtime static archives: build.sh's _seed_from_system copies the ORT
# static libs from the runner's pre-baked /opt/ragflow-native-libs/onnxruntime
# (arch-correct per TARGETARCH) into the user-cache path ONNXRUNTIME_STATIC_PREFIX
# before linking. These .a files are consumed at link time only and do NOT enter
# the final image (only the compiled /ragflow/bin is COPY --from=go-builder).
# The Dockerfile no longer pre-copies them here: pre-creating the user-cache dir
# would make _seed_from_system treat it as "already cached" and skip the copy on
# the non-matching architecture (e.g. the arm64 runner has no x64 dir), so we
# rely on build.sh to seed ORT for both amd64 and arm64. ARG ORT_VERSION stays
# because build.sh's check_ort_version_consistency greps it to cross-check the
# pinned ORT release against internal/common/environments.go.
ARG ORT_VERSION=1.29.0

RUN --mount=type=cache,id=ragflow_gomod,target=/root/.cache/gomod,sharing=locked \
    --mount=type=cache,id=ragflow_gobuild,target=/root/.cache/gobuild \
    ./build.sh --go-server
RUN install -D -m 755 /ragflow/bin/ragflow_server /release/ragflow/bin/ragflow_server && \
    touch -d @0 /release /release/ragflow /release/ragflow/bin /release/ragflow/bin/ragflow_server


##### production stage
FROM ${RAGFLOW_RUNTIME_IMAGE} AS production
USER root

WORKDIR /ragflow

ENV PYTHONPATH=/ragflow/

COPY docker/service_conf.yaml.template ./conf/service_conf.yaml.template
COPY --chmod=755 docker/entrypoint*.sh ./

COPY docker/nginx/nginx.conf docker/nginx/proxy.conf /etc/nginx/
COPY docker/nginx/zs-rag-web.conf /etc/nginx/conf.d/ragflow.conf

COPY conf conf
COPY internal/agent/templates agent/templates
# The template gallery is seeded from disk when the API starts.
COPY internal/ingestion/pipeline/template ./internal/ingestion/pipeline/template

# Wiki page-structure presets read at runtime by the Go backend
# (CompilationTemplateService.LoadWikiPresets).
COPY internal/ingestion/knowledge_compile/templates ./internal/ingestion/knowledge_compile/templates


# Copy complete directory trees so COPY does not create parent directories with
# new timestamps and change the digest of an otherwise unchanged layer.
COPY --link --from=version /release/ /
COPY --link --from=go-builder /release/ /
COPY --link --from=web-builder /release/ /

# Set environment variables
ENV HF_ENDPOINT=https://hf-mirror.com

ENTRYPOINT ["./entrypoint.sh"]
