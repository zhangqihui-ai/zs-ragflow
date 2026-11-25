#!/usr/bin/env bash
set -euo pipefail

machine_arch="$(uname -m)"
if [[ "$(uname -s)" != Linux || $EUID -ne 0 || ! "$machine_arch" =~ ^(x86_64|aarch64)$ ]]; then
    echo '请在 Linux x86_64 或 aarch64 上以 root 运行此脚本。' >&2
    exit 1
fi

package_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
engine_version=29.9.3
engine_dir="/opt/docker-offline/$engine_version"
docker_cli=/usr/local/bin/docker
compose_plugin=/usr/local/lib/docker/cli-plugins/docker-compose
compose_asset="docker-compose-linux-$machine_arch"
docker_unit=/etc/systemd/system/docker.service
docker_socket=unix:///var/run/docker.sock
daemon_config=/etc/docker/daemon.json
default_data_root=/data/docker

(cd -- "$package_dir" && sha256sum -c SHA256SUMS)
if [[ ! -f "$package_dir/$compose_asset" ]]; then
    echo "找不到 $machine_arch 架构的 Compose 安装文件。" >&2
    exit 1
fi

if command -v docker >/dev/null; then
    docker_cli="$(command -v docker)"
    if ! "$docker_cli" --host "$docker_socket" info >/dev/null 2>&1; then
        if [[ "$(readlink -f "$docker_cli")" == "$engine_dir/docker" ]] &&
            grep -Fxq "ExecStart=$engine_dir/dockerd" "$docker_unit"; then
            systemctl daemon-reload
            systemctl enable --now docker.service
        else
            echo '检测到已有 Docker，但本机守护进程不可用。请先检查已有服务，再运行安装脚本。' >&2
            exit 1
        fi
    fi
else
    if [[ ! -d /run/systemd/system ]]; then
        echo '全新安装需要目标机使用 systemd。' >&2
        exit 1
    fi
    if systemctl cat docker.service >/dev/null 2>&1 ||
        [[ -S /var/run/docker.sock || -L "$docker_cli" || -e "$docker_unit" || -L "$docker_unit" ]]; then
        echo '检测到已有 Docker 服务或套接字。请先检查现有安装。' >&2
        exit 1
    fi
    if ! command -v iptables >/dev/null; then
        echo '缺少 iptables。请先用目标发行版的离线系统包安装，再重试。' >&2
        exit 1
    fi

    temporary_dir="$(mktemp -d)"
    trap 'rm -rf -- "$temporary_dir"' EXIT
    tar --no-same-owner -xzf "$package_dir/docker-$engine_version.tgz" -C "$temporary_dir"

    mkdir -p -- "${daemon_config%/*}" "$default_data_root"
    printf '{\n  "data-root": "%s"\n}\n' "$default_data_root" > "$temporary_dir/daemon.json"
    mv -fT -- "$temporary_dir/daemon.json" "$daemon_config"
    PATH="$temporary_dir/docker:$PATH" \
        "$temporary_dir/docker/dockerd" --validate --config-file "$daemon_config"

    install -d -m 0755 "$engine_dir" /usr/local/bin
    install -m 0755 "$temporary_dir"/docker/* "$engine_dir/"
    cat > "$docker_unit" <<UNIT
[Unit]
Description=Docker Application Container Engine (SJT offline install)
Wants=network-online.target
After=network-online.target
RequiresMountsFor=$default_data_root

[Service]
Type=notify
Environment=PATH=$engine_dir:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
ExecStart=$engine_dir/dockerd
Delegate=yes
KillMode=process
LimitNOFILE=infinity
LimitNPROC=infinity
TasksMax=infinity
Restart=on-failure
RestartSec=2
TimeoutStartSec=120

[Install]
WantedBy=multi-user.target
UNIT
    ln -s "$engine_dir/docker" "$docker_cli"
    systemctl daemon-reload
    systemctl enable --now docker.service
fi

if ! "$docker_cli" compose version >/dev/null 2>&1; then
    install -D -m 0755 "$package_dir/$compose_asset" "$compose_plugin"
fi

"$docker_cli" --host "$docker_socket" version
"$docker_cli" compose version
"$docker_cli" --host "$docker_socket" info --format 'Docker 数据目录：{{.DockerRootDir}}'
