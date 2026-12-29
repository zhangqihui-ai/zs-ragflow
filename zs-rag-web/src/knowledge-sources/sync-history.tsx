import { useQuery } from "@tanstack/react-query";
import { useState, type ChangeEvent } from "react";
import { logs, sourceError, type SyncLog } from "./external-api";
import { Pagination } from "../pagination";

export const SyncLogKeys = {
  source: (id: string) => ["source-logs", id] as const,
  page: (id: string, page: number, status: string) =>
    [...SyncLogKeys.source(id), page, status] as const,
};

export const states: Record<string, string> = {
  "0": "未启动",
  "1": "同步中",
  "2": "已停止",
  "3": "已完成",
  "4": "失败",
  "5": "待执行",
};
const actions: Record<string, string> = {
  added: "新增",
  updated: "更新",
  skipped: "跳过",
  error: "错误",
  retained: "保留已有文档",
};
function LogRow({
  log,
  retry,
  busy,
}: {
  log: SyncLog;
  retry: (log: SyncLog) => void;
  busy: boolean;
}) {
  const detail = log.sync_detail;
  const start = log.time_started;
  const duration =
    start && log.update_date
      ? Math.max(
          0,
          Math.round(
            (Date.parse(log.update_date.replace(" ", "T")) - Date.parse(start.replace(" ", "T"))) /
              1000,
          ),
        )
      : 0;
  function resume() {
    retry(log);
  }
  return (
    <details className="ks-log">
      <summary>
        <strong>{states[log.status] ?? log.status}</strong>{" "}
        {log.task_type === "prune" ? "清理" : "同步"} · {log.kb_name || "托管目录"}{" "}
        <small>{log.status === "5" ? "" : start || log.update_date}</small>
      </summary>
      {log.status === "5" ? (
        <p>等待调度</p>
      ) : (
        <p>
          新增 {log.new_docs_indexed}　更新{" "}
          {Math.max(0, log.total_docs_indexed - log.new_docs_indexed)}　跳过 {detail?.skipped ?? 0}
          　错误 {log.error_count}　移除 {log.docs_removed_from_index}
        </p>
      )}
      {["3", "4"].includes(log.status) && <p>耗时 {duration} 秒</p>}
      {log.error_msg && <p role="alert">{log.error_msg}</p>}
      {log.status === "4" && log.task_type === "sync" && (
        <button type="button" disabled={busy} onClick={resume}>
          从断点重试
        </button>
      )}
      {detail?.items?.map((item, index) => (
        <p key={index}>
          {item.name} · {actions[item.action] ?? item.action}{" "}
          {item.size_bytes ? item.size_bytes + " B" : ""}
          {item.table && (
            <span className="block">
              {item.table} {item.part ? "· 分片 " + item.part : ""}{" "}
              {item.row_count != null && "· " + item.row_count + " 行"}{" "}
              {item.column_count != null && "· " + item.column_count + " 列"} {item.columns}
            </span>
          )}
          {item.targets?.map((t) => (
            <span key={t.id} className="block">
              {t.name} · {actions[t.action] ?? t.action}
            </span>
          ))}
        </p>
      ))}
      {!!detail?.truncated && <p>另有 {detail.truncated} 条明细未展示</p>}
    </details>
  );
}

export function SyncHistory({
  id,
  busy,
  retry,
}: {
  id: string;
  busy: boolean;
  retry: (log: SyncLog) => void;
}) {
  const [page, setPage] = useState(1);
  const [status, setStatus] = useState("");
  const query = useQuery({
    queryKey: SyncLogKeys.page(id, page, status),
    queryFn: ({ signal }) => logs(id, page, status, signal),
    refetchInterval: 5000,
  });
  function filter(e: ChangeEvent<HTMLSelectElement>) {
    setStatus(e.target.value);
    setPage(1);
  }
  function refresh() {
    void query.refetch();
  }
  return (
    <section className="db-history" aria-label="同步日志">
      <div className="db-line">
        <select aria-label="任务状态" onChange={filter} value={status}>
          <option value="">全部状态</option>
          {Object.entries(states).map(([key, label]) => (
            <option key={key} value={key}>
              {label}
            </option>
          ))}
        </select>
        <button onClick={refresh} disabled={query.isFetching}>
          刷新
        </button>
      </div>
      {query.isError ? (
        <p role="alert">{sourceError(query.error)}</p>
      ) : !query.data ? (
        <p role="status">正在加载…</p>
      ) : query.data.logs?.length ? (
        query.data.logs.map((log) => <LogRow key={log.id} log={log} busy={busy} retry={retry} />)
      ) : (
        <p className="ks-empty">暂无同步日志</p>
      )}
      {(query.data?.total ?? 0) > 10 && (
        <Pagination page={page} pageSize={10} setPage={setPage} total={query.data!.total} />
      )}
    </section>
  );
}
