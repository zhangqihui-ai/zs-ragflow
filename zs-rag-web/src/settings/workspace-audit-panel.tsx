import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Download, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { api, readSession } from "../session";

type PermissionAuditRow = {
  id: string;
  create_time: string;
  actor_email: string;
  category: string;
  event_type: string;
  action_type: string;
  target_type: string;
  target_id: string;
  resource_kind: string;
  resource_id: string;
  before_permission: number;
  after_permission: number;
};

type RequestAuditRow = {
  id: string;
  create_time: string;
  user_email: string;
  action: string;
  method: string;
  path: string;
  resource_kind: string;
  resource_id: string;
  status_code: number;
  latency_ms: number;
  client_ip: string;
};

type AuditTab = "permissions" | "requests";

export function WorkspaceAuditPanel({ teamPath }: { teamPath: string }) {
  const [subTab, setSubTab] = useState<AuditTab>("permissions");
  const [keywords, setKeywords] = useState("");
  const [page, setPage] = useState(1);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [permRows, setPermRows] = useState<PermissionAuditRow[]>([]);
  const [reqRows, setReqRows] = useState<RequestAuditRow[]>([]);
  const [total, setTotal] = useState(0);

  const load = useCallback(async () => {
    const token = readSession();
    if (!token) return;
    setLoading(true);
    setError("");
    try {
      const qs = new URLSearchParams({
        page: String(page),
        page_size: "20",
      });
      if (keywords.trim()) qs.set("keywords", keywords.trim());
      if (subTab === "permissions") {
        const res = await api<{ items: PermissionAuditRow[]; total: number }>(
          `${teamPath}/audit/permissions?${qs.toString()}`,
          {},
          token,
        );
        setPermRows(res?.items ?? []);
        setTotal(res?.total ?? 0);
      } else {
        const res = await api<{ items: RequestAuditRow[]; total: number }>(
          `${teamPath}/audit/requests?${qs.toString()}`,
          {},
          token,
        );
        setReqRows(res?.items ?? []);
        setTotal(res?.total ?? 0);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "加载 ClickHouse 审计日志失败");
    } finally {
      setLoading(false);
    }
  }, [teamPath, subTab, page, keywords]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleExport = async () => {
    const token = readSession();
    if (!token) return;
    const qs = new URLSearchParams({ type: subTab });
    if (keywords.trim()) qs.set("keywords", keywords.trim());
    const resp = await fetch(`${teamPath}/audit/export?${qs.toString()}`, {
      headers: { Authorization: `Bearer ${token}` },
    });
    if (!resp.ok) {
      setError("导出审计日志失败");
      return;
    }
    const blob = await resp.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `audit-${subTab}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <div className="flex rounded-md border border-border-default bg-bg-card p-0.5 text-sm">
          <button
            type="button"
            className={
              subTab === "permissions"
                ? "rounded bg-bg-base px-3 py-1 font-medium text-nav-active-text"
                : "px-3 py-1 text-text-secondary"
            }
            onClick={() => {
              setSubTab("permissions");
              setPage(1);
            }}
          >
            权限审计
          </button>
          <button
            type="button"
            className={
              subTab === "requests"
                ? "rounded bg-bg-base px-3 py-1 font-medium text-nav-active-text"
                : "px-3 py-1 text-text-secondary"
            }
            onClick={() => {
              setSubTab("requests");
              setPage(1);
            }}
          >
            操作审计
          </button>
        </div>
        <Input
          className="max-w-xs"
          placeholder="搜索操作人邮箱、事件或资源 ID"
          value={keywords}
          onChange={(e) => {
            setKeywords(e.target.value);
            setPage(1);
          }}
        />
        <Button type="button" variant="outline" onClick={() => void load()} disabled={loading}>
          <RefreshCw size={14} className="mr-1" />
          刷新
        </Button>
        <Button type="button" variant="outline" onClick={() => void handleExport()}>
          <Download size={14} className="mr-1" />
          导出 CSV
        </Button>
        <span className="ml-auto text-xs text-text-secondary">
          存储引擎：ClickHouse · 共 {total} 条
        </span>
      </div>

      {error && (
        <div className="rounded-md border border-border-default bg-bg-card px-3 py-2 text-sm text-state-error">
          {error}
        </div>
      )}

      <div className="team-table-scroll rounded-lg border border-border-default bg-bg-base">
        {subTab === "permissions" ? (
          <table className="w-full table-fixed text-left text-sm">
            <thead className="border-b border-border-default bg-bg-card text-text-secondary">
              <tr>
                <th className="w-44 px-3 py-2.5">时间 (UTC)</th>
                <th className="w-44 px-3 py-2.5">操作人</th>
                <th className="w-44 px-3 py-2.5">事件类型</th>
                <th className="px-3 py-2.5">目标 / 资源</th>
                <th className="w-28 px-3 py-2.5">掩码变更</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border-default">
              {permRows.map((row) => (
                <tr key={row.id}>
                  <td className="truncate px-3 py-2.5 text-xs text-text-secondary">{row.create_time}</td>
                  <td className="truncate px-3 py-2.5" title={row.actor_email}>
                    {row.actor_email || "—"}
                  </td>
                  <td className="truncate px-3 py-2.5 font-mono text-xs" title={row.event_type}>
                    {row.event_type}
                  </td>
                  <td className="truncate px-3 py-2.5 text-xs text-text-secondary">
                    {row.resource_kind ? `${row.resource_kind}:${row.resource_id}` : `${row.target_type}:${row.target_id}`}
                  </td>
                  <td className="px-3 py-2.5 font-mono text-xs">
                    {row.before_permission} → {row.after_permission}
                  </td>
                </tr>
              ))}
              {!permRows.length && (
                <tr>
                  <td colSpan={5} className="px-4 py-8 text-center text-text-secondary">
                    {loading ? "正在查询 ClickHouse 权限审计…" : "暂无权限审计记录。"}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        ) : (
          <table className="w-full table-fixed text-left text-sm">
            <thead className="border-b border-border-default bg-bg-card text-text-secondary">
              <tr>
                <th className="w-44 px-3 py-2.5">时间 (UTC)</th>
                <th className="w-44 px-3 py-2.5">用户</th>
                <th className="w-36 px-3 py-2.5">业务动作</th>
                <th className="px-3 py-2.5">接口路径</th>
                <th className="w-24 px-3 py-2.5">状态 / 耗时</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border-default">
              {reqRows.map((row) => (
                <tr key={row.id}>
                  <td className="truncate px-3 py-2.5 text-xs text-text-secondary">{row.create_time}</td>
                  <td className="truncate px-3 py-2.5" title={row.user_email}>
                    {row.user_email || "—"}
                  </td>
                  <td className="truncate px-3 py-2.5 font-mono text-xs">{row.action}</td>
                  <td className="truncate px-3 py-2.5 font-mono text-xs text-text-secondary" title={row.path}>
                    {row.method} {row.path}
                  </td>
                  <td className="px-3 py-2.5 text-xs">
                    {row.status_code} · {row.latency_ms}ms
                  </td>
                </tr>
              ))}
              {!reqRows.length && (
                <tr>
                  <td colSpan={5} className="px-4 py-8 text-center text-text-secondary">
                    {loading ? "正在查询 ClickHouse 操作审计…" : "暂无操作审计记录。"}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        )}
      </div>

      {total > 20 && (
        <div className="flex items-center justify-end gap-2 text-sm">
          <Button type="button" variant="outline" disabled={page <= 1} onClick={() => setPage((p) => p - 1)}>
            上一页
          </Button>
          <span className="text-text-secondary">第 {page} 页</span>
          <Button
            type="button"
            variant="outline"
            disabled={page * 20 >= total}
            onClick={() => setPage((p) => p + 1)}
          >
            下一页
          </Button>
        </div>
      )}
    </div>
  );
}
