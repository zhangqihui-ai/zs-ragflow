import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Pencil, Plus, Shield, Trash2 } from "lucide-react";
import { useCallback, useEffect, useState, type FormEvent } from "react";
import { FormDialog } from "../form-dialog";
import { api, readSession } from "../session";

export type RolePermissionItem = {
  feature: string;
  action_mask: number;
};

export type TenantRoleItem = {
  id: string;
  tenant_id: string;
  name: string;
  base_role: string;
  is_builtin: boolean;
  is_default: boolean;
  description: string;
  permissions: RolePermissionItem[];
};

const FeatureLabels: Record<string, string> = {
  dataset: "知识库",
  document: "文档",
  chat: "问答助手",
  agent: "智能体",
  model: "模型",
  mcp: "MCP",
  connector: "数据源",
  audit: "审计日志",
};

const ActionBits = [
  { bit: 1, label: "启用" },
  { bit: 2, label: "读取" },
  { bit: 4, label: "写入" },
  { bit: 8, label: "共享" },
] as const;

const BaseRoleLabels: Record<string, string> = {
  owner: "Owner",
  admin: "Admin",
  normal: "Editor",
  viewer: "Viewer",
};

function platformFeatureCeiling(baseRole: string, feature: string): number {
  const full = 1 | 2 | 4 | 8;
  const readOnly = 1 | 2;
  if (baseRole === "owner" || baseRole === "admin") return full;
  if (baseRole === "normal") {
    return feature === "model" || feature === "mcp" || feature === "audit" ? readOnly : full;
  }
  if (baseRole === "viewer") {
    return feature === "audit" ? 0 : readOnly;
  }
  return 0;
}

function defaultPermMapForBaseRole(baseRole: string): Record<string, number> {
  return Object.fromEntries(
    Object.keys(FeatureLabels).map((feat) => [feat, platformFeatureCeiling(baseRole, feat)]),
  );
}

async function roleRequest<T>(path: string, method = "GET", body?: unknown) {
  const token = readSession();
  if (!token) throw new Error("请先登录。");
  return api<T>(
    path,
    {
      method,
      headers: body ? { "Content-Type": "application/json" } : undefined,
      body: body ? JSON.stringify(body) : undefined,
    },
    token,
  );
}

export function WorkspaceRolesPanel({
  teamPath,
  canManage,
  isOwner,
  onRolesChanged,
}: {
  teamPath: string;
  canManage: boolean;
  isOwner: boolean;
  onRolesChanged?: () => void;
}) {
  const [roles, setRoles] = useState<TenantRoleItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [modalMode, setModalMode] = useState<null | { kind: "create" } | { kind: "edit"; role: TenantRoleItem }>(null);
  const [name, setName] = useState("");
  const [baseRole, setBaseRole] = useState("normal");
  const [description, setDescription] = useState("");
  const [permMap, setPermMap] = useState<Record<string, number>>(() =>
    defaultPermMapForBaseRole("normal"),
  );

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const data = await roleRequest<TenantRoleItem[]>(teamPath + "/roles");
      setRoles(data ?? []);
    } catch (e) {
      setError(e instanceof Error ? e.message : "加载角色列表失败");
    } finally {
      setLoading(false);
    }
  }, [teamPath]);

  useEffect(() => {
    void load();
  }, [load]);

  const openCreateModal = () => {
    setError("");
    setName("");
    setBaseRole("normal");
    setDescription("");
    setPermMap(defaultPermMapForBaseRole("normal"));
    setModalMode({ kind: "create" });
  };

  const openEditModal = (role: TenantRoleItem) => {
    setError("");
    setName(role.name);
    setBaseRole(role.base_role);
    setDescription(role.description ?? "");
    const nextMap = defaultPermMapForBaseRole(role.base_role);
    for (const p of role.permissions) {
      nextMap[p.feature] = p.action_mask & platformFeatureCeiling(role.base_role, p.feature);
    }
    setPermMap(nextMap);
    setModalMode({ kind: "edit", role });
  };

  const handleBaseRoleChange = (nextBaseRole: string) => {
    setBaseRole(nextBaseRole);
    setPermMap((prev) =>
      Object.fromEntries(
        Object.keys(FeatureLabels).map((feat) => [
          feat,
          (prev[feat] ?? platformFeatureCeiling(nextBaseRole, feat)) &
            platformFeatureCeiling(nextBaseRole, feat),
        ]),
      ),
    );
  };

  const togglePermBit = (feature: string, bit: number) => {
    const ceiling = platformFeatureCeiling(baseRole, feature);
    if ((ceiling & bit) === 0) return;
    setPermMap((prev) => {
      const current = (prev[feature] ?? 0) & ceiling;
      const next = current ^ bit;
      return { ...prev, [feature]: next & ceiling };
    });
  };

  const handleSubmitModal = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!modalMode) return;
    setBusy(true);
    setError("");
    try {
      const permissions = Object.keys(FeatureLabels).map((feature) => ({
        feature,
        action_mask: (permMap[feature] ?? 0) & platformFeatureCeiling(baseRole, feature),
      }));
      if (modalMode.kind === "create") {
        await roleRequest(teamPath + "/roles", "POST", {
          name: name.trim(),
          base_role: baseRole,
          description: description.trim(),
          permissions,
        });
      } else {
        await roleRequest(
          teamPath + "/roles/" + encodeURIComponent(modalMode.role.id),
          "PATCH",
          {
            name: name.trim(),
            description: description.trim(),
            permissions,
          },
        );
      }
      setModalMode(null);
      await load();
      onRolesChanged?.();
    } catch (e) {
      setError(
        e instanceof Error
          ? e.message
          : modalMode.kind === "create"
            ? "创建角色失败"
            : "更新角色失败",
      );
    } finally {
      setBusy(false);
    }
  };

  const handleDelete = async (role: TenantRoleItem) => {
    if (!window.confirm(`确定删除自定义角色「${role.name}」吗？`)) return;
    setBusy(true);
    setError("");
    try {
      await roleRequest(teamPath + "/roles/" + encodeURIComponent(role.id), "DELETE");
      await load();
      onRolesChanged?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : "删除角色失败");
    } finally {
      setBusy(false);
    }
  };

  const handleToggleDefault = async (role: TenantRoleItem) => {
    setBusy(true);
    setError("");
    try {
      await roleRequest(teamPath + "/roles/" + encodeURIComponent(role.id), "PATCH", {
        name: role.name,
        is_default: !role.is_default,
      });
      await load();
      onRolesChanged?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : "更新默认角色失败");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3 text-sm text-text-secondary">
        <span className="min-w-0">
          租户自定义角色受基础平台角色上界约束，只能收窄权限，防止越权提权。
        </span>
        {canManage && (
          <Button type="button" variant="outline" onClick={openCreateModal} disabled={busy}>
            <Plus size={14} className="mr-1" />
            新建角色
          </Button>
        )}
      </div>
      {error && !modalMode && (
        <div className="rounded-md border border-border-default bg-bg-card px-3 py-2 text-sm text-state-error">
          {error}
        </div>
      )}
      <div className="team-table-scroll rounded-lg border border-border-default bg-bg-base">
        <table className="w-full table-fixed text-left text-sm">
          <thead className="border-b border-border-default bg-bg-card text-text-secondary">
            <tr>
              <th className="w-44 px-4 py-3">角色名称</th>
              <th className="w-24 px-4 py-3">能力上界</th>
              <th className="px-4 py-3">功能权限矩阵</th>
              {canManage && <th className="w-44 px-4 py-3 text-right">操作</th>}
            </tr>
          </thead>
          <tbody className="divide-y divide-border-default">
            {roles.map((r) => {
              const editableCustom = !r.is_builtin && (r.base_role !== "admin" || isOwner);
              return (
                <tr key={r.id}>
                  <td className="px-4 py-3">
                    <div className="flex items-center gap-2 min-w-0">
                      <Shield size={14} className="shrink-0 text-text-secondary" />
                      <span className="truncate font-medium" title={r.name}>
                        {r.name}
                      </span>
                      {r.is_builtin && (
                        <span className="shrink-0 rounded border border-border-default px-1.5 py-0.5 text-xs text-text-secondary">
                          内置
                        </span>
                      )}
                      {r.is_default && (
                        <span className="shrink-0 rounded border border-border-default bg-bg-card px-1.5 py-0.5 text-xs text-nav-active-text">
                          默认
                        </span>
                      )}
                    </div>
                    {r.description && (
                      <div className="mt-1 truncate text-xs text-text-secondary" title={r.description}>
                        {r.description}
                      </div>
                    )}
                  </td>
                  <td className="px-4 py-3 text-text-secondary">
                    {BaseRoleLabels[r.base_role] ?? r.base_role}
                  </td>
                  <td className="px-4 py-3">
                    <div className="flex flex-wrap gap-1.5">
                      {r.permissions.map((p) => (
                        <span
                          key={p.feature}
                          className="rounded border border-border-default bg-bg-card px-2 py-0.5 text-xs text-text-secondary"
                        >
                          {FeatureLabels[p.feature] ?? p.feature}:{" "}
                          {p.action_mask === 0
                            ? "无"
                            : ActionBits.filter((b) => (p.action_mask & b.bit) !== 0)
                                .map((b) => b.label)
                                .join("/")}
                        </span>
                      ))}
                    </div>
                  </td>
                  {canManage && (
                    <td className="px-4 py-3 text-right">
                      <div className="flex items-center justify-end gap-2">
                        <button
                          type="button"
                          className="text-xs text-text-secondary hover:underline"
                          disabled={busy || r.base_role === "owner" || (r.base_role === "admin" && !isOwner)}
                          onClick={() => void handleToggleDefault(r)}
                        >
                          {r.is_default ? "取消默认" : "设为默认"}
                        </button>
                        {editableCustom && (
                          <>
                            <button
                              type="button"
                              className="workspace-row-action"
                              title="编辑角色"
                              aria-label={`编辑角色 ${r.name}`}
                              disabled={busy}
                              onClick={() => openEditModal(r)}
                            >
                              <Pencil size={14} />
                            </button>
                            <button
                              type="button"
                              className="workspace-row-action"
                              title="删除角色"
                              aria-label={`删除角色 ${r.name}`}
                              disabled={busy}
                              onClick={() => void handleDelete(r)}
                            >
                              <Trash2 size={14} />
                            </button>
                          </>
                        )}
                      </div>
                    </td>
                  )}
                </tr>
              );
            })}
            {!roles.length && (
              <tr>
                <td colSpan={canManage ? 4 : 3} className="px-4 py-8 text-center text-text-secondary">
                  {loading ? "正在加载角色权限…" : "暂无角色配置。"}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>

      {modalMode && (
        <FormDialog
          title={modalMode.kind === "create" ? "新建自定义角色" : `编辑角色 · ${modalMode.role.name}`}
          submitLabel={modalMode.kind === "create" ? "创建角色" : "保存修改"}
          busy={busy}
          error={error}
          onSubmit={handleSubmitModal}
          onDismiss={() => setModalMode(null)}
          container={window.parent.document.body}
        >
          <label>
            角色名称
            <Input
              required
              maxLength={64}
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="如：知识库维护者、外部协作者"
            />
          </label>
          <label>
            基础平台角色（权限上界）
            <select
              value={baseRole}
              onChange={(e) => handleBaseRoleChange(e.target.value)}
              disabled={busy || modalMode.kind === "edit"}
            >
              {isOwner && <option value="admin">Admin</option>}
              <option value="normal">Editor</option>
              <option value="viewer">Viewer</option>
            </select>
          </label>
          <label>
            角色说明
            <Input
              maxLength={256}
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="可选：说明该岗位的职责边界"
            />
          </label>
          <div className="space-y-2">
            <div className="text-sm font-medium">功能权限矩阵</div>
            <div className="max-h-56 space-y-1.5 overflow-y-auto rounded border border-border-default p-2 text-xs">
              {Object.entries(FeatureLabels).map(([feat, label]) => {
                const ceiling = platformFeatureCeiling(baseRole, feat);
                return (
                  <div key={feat} className="flex items-center justify-between gap-2 py-1">
                    <span className="font-medium">{label}</span>
                    <div className="flex gap-3">
                      {ActionBits.map((b) => {
                        const allowed = (ceiling & b.bit) !== 0;
                        return (
                          <label
                            key={b.bit}
                            className={
                              allowed
                                ? "flex items-center gap-1"
                                : "flex items-center gap-1 opacity-40"
                            }
                          >
                            <input
                              type="checkbox"
                              disabled={!allowed || busy}
                              checked={allowed && ((permMap[feat] ?? 0) & b.bit) !== 0}
                              onChange={() => togglePermBit(feat, b.bit)}
                            />
                            {b.label}
                          </label>
                        );
                      })}
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        </FormDialog>
      )}
    </div>
  );
}
