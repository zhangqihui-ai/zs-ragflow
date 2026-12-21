import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Plus, Shield, Trash2 } from "lucide-react";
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
}: {
  teamPath: string;
  canManage: boolean;
  isOwner: boolean;
}) {
  const [roles, setRoles] = useState<TenantRoleItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState("");
  const [baseRole, setBaseRole] = useState("normal");
  const [description, setDescription] = useState("");
  const [permMap, setPermMap] = useState<Record<string, number>>(() =>
    Object.fromEntries(Object.keys(FeatureLabels).map((k) => [k, 7])),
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

  const toggleCreateBit = (feature: string, bit: number) => {
    setPermMap((prev) => ({ ...prev, [feature]: (prev[feature] ?? 0) ^ bit }));
  };

  const handleCreate = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setBusy(true);
    setError("");
    try {
      await roleRequest(teamPath + "/roles", "POST", {
        name: name.trim(),
        base_role: baseRole,
        description: description.trim(),
        permissions: Object.entries(permMap).map(([feature, action_mask]) => ({
          feature,
          action_mask,
        })),
      });
      setCreating(false);
      setName("");
      setDescription("");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "创建角色失败");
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
          <Button type="button" variant="outline" onClick={() => setCreating(true)} disabled={busy}>
            <Plus size={14} className="mr-1" />
            新建角色
          </Button>
        )}
      </div>
      {error && (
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
              {canManage && <th className="w-36 px-4 py-3 text-right">操作</th>}
            </tr>
          </thead>
          <tbody className="divide-y divide-border-default">
            {roles.map((r) => (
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
                    <div className="flex justify-end gap-2">
                      <button
                        type="button"
                        className="text-xs text-text-secondary hover:underline"
                        disabled={busy || r.base_role === "owner"}
                        onClick={() => void handleToggleDefault(r)}
                      >
                        {r.is_default ? "取消默认" : "设为默认"}
                      </button>
                      {!r.is_builtin && (
                        <button
                          type="button"
                          className="workspace-row-action"
                          title="删除角色"
                          disabled={busy}
                          onClick={() => void handleDelete(r)}
                        >
                          <Trash2 size={14} />
                        </button>
                      )}
                    </div>
                  </td>
                )}
              </tr>
            ))}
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

      {creating && (
        <FormDialog
          title="新建自定义角色"
          submitLabel="创建角色"
          busy={busy}
          error={error}
          onSubmit={handleCreate}
          onDismiss={() => setCreating(false)}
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
              onChange={(e) => setBaseRole(e.target.value)}
              disabled={busy}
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
              {Object.entries(FeatureLabels).map(([feat, label]) => (
                <div key={feat} className="flex items-center justify-between gap-2 py-1">
                  <span className="font-medium">{label}</span>
                  <div className="flex gap-3">
                    {ActionBits.map((b) => (
                      <label key={b.bit} className="flex items-center gap-1">
                        <input
                          type="checkbox"
                          checked={((permMap[feat] ?? 0) & b.bit) !== 0}
                          onChange={() => toggleCreateBit(feat, b.bit)}
                        />
                        {b.label}
                      </label>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          </div>
        </FormDialog>
      )}
    </div>
  );
}
