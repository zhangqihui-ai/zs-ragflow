import { ShieldCheck, Trash2 } from "lucide-react";
import { useCallback, useEffect, useState, type FormEvent } from "react";
import { FormDialog } from "./form-dialog";
import { api, readSession } from "./session";
import { loadWorkspaces } from "./workspace-api";

type GrantItem = {
  id: string;
  subject_type: "user" | "department" | "tenant";
  subject_id: string;
  subject_name: string;
  subject_detail?: string;
  permission_mask: number;
  expires_at?: number | null;
};

type DeptOption = { id: string; name: string; parent_id: string | null; kind?: string };
type MemberOption = { user_id: string; nickname: string; email: string };

const MaskLabels: Record<number, string> = {
  1: "只读（禁下载）",
  2: "可编辑",
  4: "管理",
  8: "所有者",
};

function maskLabel(mask: number) {
  if (mask >= 8) return MaskLabels[8];
  if (mask >= 4) return MaskLabels[4];
  if (mask >= 2) return MaskLabels[2];
  return MaskLabels[1];
}

export function ResourceAclDialog({
  resourceKind,
  resourceId,
  resourceName,
  onClose,
}: {
  resourceKind: "dataset" | "document";
  resourceId: string;
  resourceName: string;
  onClose: () => void;
}) {
  const [tenantId, setTenantId] = useState("");
  const [grants, setGrants] = useState<GrantItem[]>([]);
  const [departments, setDepartments] = useState<DeptOption[]>([]);
  const [members, setMembers] = useState<MemberOption[]>([]);
  const [subjectType, setSubjectType] = useState<"tenant" | "department" | "user">("department");
  const [subjectId, setSubjectId] = useState("");
  const [permissionMask, setPermissionMask] = useState(1);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const loadAll = useCallback(async () => {
    const token = readSession();
    if (!token) return;
    setLoading(true);
    setError("");
    try {
      const ws = await loadWorkspaces();
      const currentId = ws.current_id;
      setTenantId(currentId);
      const base = `/api/v1/tenants/${encodeURIComponent(currentId)}`;
      const [grantList, memberRes] = await Promise.all([
        api<GrantItem[]>(
          `${base}/grants?resource_kind=${encodeURIComponent(resourceKind)}&resource_id=${encodeURIComponent(resourceId)}`,
          {},
          token,
        ),
        api<{ items: MemberOption[] }>(`${base}/users?page=1&page_size=100`, {}, token),
      ]);
      setGrants(grantList ?? []);
      setMembers(memberRes?.items ?? []);
      try {
        const deptRes = await api<{ departments: DeptOption[] }>(`${base}/departments`, {}, token);
        setDepartments(deptRes?.departments ?? []);
      } catch {
        setDepartments([]);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "加载资源权限失败");
    } finally {
      setLoading(false);
    }
  }, [resourceKind, resourceId]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const handleAdd = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const token = readSession();
    if (!token || !tenantId) return;
    const targetId = subjectType === "tenant" ? tenantId : subjectId;
    if (!targetId) {
      setError("请选择授权对象");
      return;
    }
    setBusy(true);
    setError("");
    try {
      await api(
        `/api/v1/tenants/${encodeURIComponent(tenantId)}/grants`,
        {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            resource_kind: resourceKind,
            resource_id: resourceId,
            grants: [
              {
                subject_type: subjectType,
                subject_id: targetId,
                permission_mask: permissionMask,
              },
            ],
          }),
        },
        token,
      );
      setSubjectId("");
      await loadAll();
    } catch (e) {
      setError(e instanceof Error ? e.message : "添加授权失败");
    } finally {
      setBusy(false);
    }
  };

  const handleRevoke = async (grant: GrantItem) => {
    const token = readSession();
    if (!token || !tenantId) return;
    setBusy(true);
    setError("");
    try {
      await api(
        `/api/v1/tenants/${encodeURIComponent(tenantId)}/grants/${encodeURIComponent(grant.id)}`,
        { method: "DELETE" },
        token,
      );
      await loadAll();
    } catch (e) {
      setError(e instanceof Error ? e.message : "撤销授权失败");
    } finally {
      setBusy(false);
    }
  };

  return (
    <FormDialog
      title={`权限设置 · ${resourceName}`}
      submitLabel="添加 / 更新授权"
      busy={busy}
      error={error}
      onSubmit={handleAdd}
      onDismiss={onClose}
    >
      <div className="space-y-3">
        <div className="flex items-center gap-2 text-xs text-text-secondary">
          <ShieldCheck size={14} />
          <span>支持按空间全员、组织部门（含下级继承）或具体成员独立授权；只读权限禁止下载原件。</span>
        </div>

        <label>
          授权主体类型
          <select
            value={subjectType}
            onChange={(e) => {
              setSubjectType(e.target.value as "tenant" | "department" | "user");
              setSubjectId("");
            }}
            disabled={busy}
          >
            <option value="department">组织部门 / 项目组</option>
            <option value="user">空间成员</option>
            <option value="tenant">空间全员</option>
          </select>
        </label>

        {subjectType === "department" && (
          <label>
            选择部门或项目组
            <select value={subjectId} onChange={(e) => setSubjectId(e.target.value)} disabled={busy}>
              <option value="">请选择…</option>
              {departments.map((d) => (
                <option key={d.id} value={d.id}>
                  {d.name} {d.kind === "project" ? "(项目组)" : ""}
                </option>
              ))}
            </select>
          </label>
        )}

        {subjectType === "user" && (
          <label>
            选择成员
            <select value={subjectId} onChange={(e) => setSubjectId(e.target.value)} disabled={busy}>
              <option value="">请选择…</option>
              {members.map((m) => (
                <option key={m.user_id} value={m.user_id}>
                  {m.nickname} ({m.email})
                </option>
              ))}
            </select>
          </label>
        )}

        <label>
          权限级别
          <select
            value={permissionMask}
            onChange={(e) => setPermissionMask(Number(e.target.value))}
            disabled={busy}
          >
            <option value={1}>只读（可检索问答与预览，禁下载原件）</option>
            <option value={2}>可编辑（可上传、编辑文档与下载原件）</option>
            <option value={4}>管理（可删除资源与管理授权）</option>
          </select>
        </label>

        <div className="space-y-1.5 pt-2">
          <div className="text-xs font-medium text-text-secondary">当前有效授权 ({grants.length})</div>
          <div className="max-h-48 divide-y divide-border-default overflow-y-auto rounded border border-border-default">
            {grants.map((g) => (
              <div key={g.id} className="flex items-center justify-between gap-2 px-3 py-2 text-xs">
                <div className="min-w-0">
                  <div className="truncate font-medium">
                    {g.subject_name || g.subject_id}
                    <span className="ml-1.5 text-text-secondary">
                      [{g.subject_type === "tenant" ? "全员" : g.subject_type === "department" ? "组织" : "成员"}]
                    </span>
                  </div>
                  {g.subject_detail && <div className="truncate text-text-secondary">{g.subject_detail}</div>}
                </div>
                <div className="flex shrink-0 items-center gap-2">
                  <span className="rounded border border-border-default bg-bg-card px-1.5 py-0.5">
                    {maskLabel(g.permission_mask)}
                  </span>
                  {g.permission_mask < 8 && (
                    <button
                      type="button"
                      title="撤销授权"
                      disabled={busy}
                      onClick={() => void handleRevoke(g)}
                      className="text-text-secondary hover:text-state-error"
                    >
                      <Trash2 size={14} />
                    </button>
                  )}
                </div>
              </div>
            ))}
            {!grants.length && (
              <div className="px-3 py-4 text-center text-xs text-text-secondary">
                {loading ? "正在加载授权列表…" : "暂无显式授权记录。"}
              </div>
            )}
          </div>
        </div>
      </div>
    </FormDialog>
  );
}
