import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ChevronRight, Download, RefreshCw } from "lucide-react";
import { Fragment, useEffect, useState } from "react";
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
  trace_id: string;
  client_ip: string;
  before_json: string;
  after_json: string;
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
  trace_id: string;
  safe_params_json: string;
  client_ip: string;
};

type AuditTab = "permissions" | "requests";

type AuditRow = PermissionAuditRow | RequestAuditRow;
const events: Record<string, string> = {
  "tenant.member.added": "添加成员",
  "tenant.member.removed": "移除成员",
  "tenant.member.left": "退出企业",
  "tenant.member.role_changed": "成员角色变更",
  "tenant.role.created": "创建角色",
  "tenant.role.updated": "修改角色",
  "tenant.role.deleted": "删除角色",
  "resource.visibility.updated": "可见范围变更",
  "resource.grant.updated": "资源授权变更",
  "resource.grant.revoked": "撤销资源授权",
  "resource.owner.transferred": "转交资源",
  "document.download": "下载文档",
  "dataset.retrieve": "知识库检索",
  "chat.query": "聊天问答",
};
const resources: Record<string, string> = {
  acl: "资源授权",
  role: "角色",
  department: "部门",
  member: "成员",
  workspace: "企业空间",
  dataset: "知识库",
  document: "文档",
  api: "接口",
};
function label(code: string) {
  const [group, method] = code.split(".");
  if (events[code]) return events[code];
  return resources[group] && ["post", "delete", "put", "patch"].includes(method)
    ? resources[group] + " · " + method.toUpperCase()
    : code;
}
function formatted(value: string) {
  if (!value || value === "null") return "—";
  try {
    return JSON.stringify(JSON.parse(value), null, 2);
  } catch {
    return value;
  }
}
function details(row: AuditRow) {
  const resource = [row.resource_kind, row.resource_id].filter(Boolean).join(" · ");
  const permission = "event_type" in row;
  return (
    <div className="space-y-2 bg-bg-card p-4 text-xs">
      <p>
        {permission ? row.actor_email : row.user_email} · {permission ? row.event_type : row.action}{" "}
        · {row.create_time} UTC
      </p>
      <p>
        资源 {resource || "—"} · Trace ID {row.trace_id || "—"} · IP {row.client_ip || "—"}
      </p>
      {permission ? (
        <>
          <p>
            目标 {row.target_type} · {row.target_id}　动作 {row.action_type}　权限掩码{" "}
            {row.before_permission} → {row.after_permission}
          </p>
          <div className="grid gap-3 md:grid-cols-2">
            <div>
              变更前<pre>{formatted(row.before_json)}</pre>
            </div>
            <div>
              变更后<pre>{formatted(row.after_json)}</pre>
            </div>
          </div>
        </>
      ) : (
        <>
          <p>
            {row.method} {row.path}
          </p>
          <div>
            安全参数<pre>{formatted(row.safe_params_json)}</pre>
          </div>
        </>
      )}
    </div>
  );
}
const ranges = ["全部", "近 24 小时", "近 7 天", "近 30 天"];
const days = [0, 1, 7, 30];
export function WorkspaceAuditPanel({ teamPath }: { teamPath: string }) {
  const [subTab, setSubTab] = useState<AuditTab>("permissions");
  const [keywords, setKeywords] = useState("");
  const [range, setRange] = useState(0);
  const [until, setUntil] = useState(Date.now);
  const [page, setPage] = useState(1);
  const [expanded, setExpanded] = useState("");
  const [error, setError] = useState("");
  const [result, setResult] = useState<{ items: AuditRow[]; total: number }>();
  const [exporting, setExporting] = useState(false);
  const filters = new URLSearchParams();
  if (keywords.trim()) filters.set("keywords", keywords.trim());
  if (range) {
    filters.set("start_time", new Date(until - days[range] * 86400000).toISOString());
    filters.set("end_time", new Date(until).toISOString());
  }
  const query = filters.toString();
  const permissions = subTab === "permissions";
  useEffect(() => {
    const request = new AbortController();
    setResult(undefined);
    setError("");
    setExpanded("");
    const params = new URLSearchParams(query);
    params.set("page", String(page));
    params.set("page_size", "20");
    api<{ items: AuditRow[]; total: number }>(
      teamPath + "/audit/" + subTab + "?" + params,
      { signal: request.signal },
      readSession(),
    )
      .then((data) => {
        if (!request.signal.aborted)
          setResult({ items: data?.items ?? [], total: data?.total ?? 0 });
      })
      .catch((reason) => {
        if (!request.signal.aborted) setError(reason.message || "加载审计日志失败");
      });
    return () => request.abort();
  }, [query, teamPath, page, subTab, until]);
  async function handleExport() {
    const token = readSession();
    if (!token) return;
    setExporting(true);
    setError("");
    try {
      const params = new URLSearchParams(query);
      params.set("type", subTab);
      const resp = await fetch(teamPath + "/audit/export?" + params, {
        headers: { Authorization: "Bearer " + token },
      });
      if (!resp.ok || !resp.headers.get("content-type")?.includes("text/csv")) throw Error();
      const url = URL.createObjectURL(await resp.blob());
      const link = document.createElement("a");
      link.href = url;
      link.download = "audit-" + subTab + ".csv";
      link.click();
      URL.revokeObjectURL(url);
    } catch {
      setError("导出审计日志失败，请稍后重试。");
    } finally {
      setExporting(false);
    }
  }
  const total = result?.total ?? 0;
  return (
    <div className="space-y-3">
      <div className="enterprise-filters">
        <div className="dept-modes flex" role="group" aria-label="审计类型">
          {(["permissions", "requests"] as const).map((tab) => (
            <button
              key={tab}
              aria-pressed={subTab === tab}
              onClick={() => {
                setSubTab(tab);
                setPage(1);
              }}
            >
              {tab === "permissions" ? "权限审计" : "操作审计"}
            </button>
          ))}
        </div>
        <select
          className="h-9 rounded-md border border-border-default bg-bg-base px-2"
          aria-label="时间范围"
          value={range}
          onChange={(e) => {
            setRange(Number(e.target.value));
            setUntil(Date.now());
            setPage(1);
          }}
        >
          {ranges.map((name, i) => (
            <option key={name} value={i}>
              {name}
            </option>
          ))}
        </select>
        <Input
          type="search"
          aria-label="搜索审计日志"
          placeholder="搜索邮箱、事件代码或资源 ID"
          value={keywords}
          onChange={(e) => {
            setKeywords(e.target.value);
            setPage(1);
          }}
        />
        <Button variant="outline" onClick={() => setUntil(Date.now())}>
          <RefreshCw size={14} />
          刷新
        </Button>
        <Button variant="outline" disabled={!result || exporting} onClick={handleExport}>
          <Download size={14} />
          {exporting ? "导出中…" : "导出 CSV"}
        </Button>
        <span className="ml-auto text-xs text-text-secondary">
          {result && "共 " + total + " 条 · "}最多导出 500 条
        </span>
      </div>
      {error && (
        <p className="text-sm text-state-error" role="alert">
          {error}
        </p>
      )}
      <div className="team-table-scroll rounded-lg border border-border-default">
        <table className="enterprise-audit w-full table-fixed text-left text-sm">
          <thead className="bg-bg-card text-text-secondary">
            <tr>
              <th className="w-48">时间 (UTC)</th>
              <th className="w-44">操作人</th>
              <th className="w-44">{permissions ? "事件类型" : "业务动作"}</th>
              <th>{permissions ? "目标 / 资源" : "接口路径"}</th>
              <th className="w-36">{permissions ? "掩码变更" : "HTTP / 耗时"}</th>
            </tr>
          </thead>
          <tbody>
            {result?.items.map((row) => {
              const open = expanded === row.id;
              const permission = "event_type" in row;
              const code = permission ? row.event_type : row.action;
              const actor = permission ? row.actor_email : row.user_email;
              const target = permission
                ? row.resource_kind
                  ? row.resource_kind + ":" + row.resource_id
                  : row.target_type + ":" + row.target_id
                : row.method + " " + row.path;
              function toggle() {
                setExpanded(open ? "" : row.id);
              }
              return (
                <Fragment key={row.id}>
                  <tr className="cursor-pointer" onClick={toggle}>
                    <td title={row.create_time}>
                      <button
                        className="flex w-full items-center gap-1 text-xs"
                        aria-expanded={open}
                        aria-label={(open ? "收起" : "查看") + "详情 " + row.create_time}
                        onClick={(e) => {
                          e.stopPropagation();
                          toggle();
                        }}
                      >
                        <ChevronRight size={14} className={open ? "rotate-90" : ""} />
                        {row.create_time.slice(0, 19)}
                      </button>
                    </td>
                    <td title={actor}>{actor || "—"}</td>
                    <td title={code}>{label(code)}</td>
                    <td className="text-xs text-text-secondary" title={target}>
                      {target}
                    </td>
                    <td className="text-xs">
                      {permission ? (
                        row.before_permission === row.after_permission ? (
                          "—"
                        ) : (
                          row.before_permission + " → " + row.after_permission
                        )
                      ) : (
                        <>
                          <span
                            className="http-indicator"
                            data-family={Math.floor(row.status_code / 100)}
                          />
                          {row.status_code} · {row.latency_ms} ms
                        </>
                      )}
                    </td>
                  </tr>
                  {open && (
                    <tr>
                      <td colSpan={5}>{details(row)}</td>
                    </tr>
                  )}
                </Fragment>
              );
            })}
            {!result?.items.length && (
              <tr>
                <td colSpan={5} className="text-center text-text-secondary">
                  <p className="p-6">
                    {result
                      ? "暂无符合条件的审计记录"
                      : error
                        ? "查询失败，请刷新重试"
                        : "正在查询…"}
                  </p>
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
      {total > 20 && (
        <div className="flex items-center justify-end gap-2 text-sm">
          <Button variant="outline" disabled={page <= 1} onClick={() => setPage(page - 1)}>
            上一页
          </Button>
          第 {page} 页
          <Button variant="outline" disabled={page * 20 >= total} onClick={() => setPage(page + 1)}>
            下一页
          </Button>
        </div>
      )}
    </div>
  );
}
