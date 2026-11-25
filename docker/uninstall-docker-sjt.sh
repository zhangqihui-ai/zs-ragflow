#!/usr/bin/env bash
set -euo pipefail

if (( EUID != 0 )); then
    echo '请以 root 运行此脚本。' >&2
    exit 1
fi

package_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
engine_dir=/opt/docker-offline/29.9.3
docker_cli=/usr/local/bin/docker
compose_plugin=/usr/local/lib/docker/cli-plugins/docker-compose
docker_unit=/etc/systemd/system/docker.service

if [[ ! -f "$docker_unit" || -L "$docker_unit" ]] ||
    ! grep -Fxq 'Description=Docker Application Container Engine (SJT offline install)' "$docker_unit" ||
    ! grep -Fxq "ExecStart=$engine_dir/dockerd" "$docker_unit" ||
    [[ "$(systemctl show -p FragmentPath --value docker.service)" != "$docker_unit" ||
       ! -L "$docker_cli" || "$(readlink -- "$docker_cli")" != "$engine_dir/docker" ]]; then
    echo '未找到 SJT 脚本安装的 Docker Engine，未执行卸载。' >&2
    exit 1
fi

systemctl disable --now docker.service

if [[ -f "$compose_plugin" && ! -L "$compose_plugin" ]] &&
    cmp -s -- "$compose_plugin" "$package_dir/docker-compose-linux-$(uname -m)"; then
    rm -- "$compose_plugin"
fi

rm -- "$docker_cli" "$docker_unit"
rm -f -- "$engine_dir"/{docker,dockerd,containerd,containerd-shim-runc-v2,ctr,runc,docker-init,docker-proxy}
rmdir --ignore-fail-on-non-empty -- "$engine_dir"
systemctl daemon-reload

echo 'SJT Docker 已卸载，Docker 配置、镜像和数据卷已保留。'
