import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type MouseEvent, type ChangeEvent } from "react";
import { Dialog } from "./dialogs";
import { SourceEditor } from "./source-editor";
import { connector, logs, sourceError, type SyncLog } from "./external-api";
import { Pagination } from "../pagination";
import { FileKeys } from "./files-api";
import { Link } from "react-router";
import { filesPath } from "../library-routes";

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
export function LogRow({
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
export function ExternalCard({ entry, title }: { entry: SourceEntry; title: string }) {
  const client = useQueryClient();
  const [modal, setModal] = useState("");
  const [page, setPage] = useState(1);
  const [filter, setFilter] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const { id, status } = entry;
  const query = useQuery({
    queryKey: ["source-logs", id, page, filter],
    queryFn: ({ signal }) => logs(id, page, filter, signal),
    enabled: modal === "logs",
    refetchInterval: 5000,
  });
  function close() {
    setModal("");
    setError("");
  }
  function open(e: MouseEvent<HTMLButtonElement>) {
    setError("");
    setModal(e.currentTarget.value);
    setPage(1);
    setFilter("");
  }
  function change(e: ChangeEvent<HTMLSelectElement>) {
    setFilter(e.target.value);
    setPage(1);
  }
  function refresh() {
    void query.refetch();
  }
  async function run(action: string, log?: SyncLog) {
    setBusy(true);
    setError("");
    try {
      if (action === "delete") await connector("/" + id, "DELETE");
      else if (log)
        await connector("/" + id + "/resume-failed-sync", "POST", {
          kb_id: log.kb_id,
          task_id: log.id,
        });
      else await connector("/" + id, "PATCH", { status: action });
      void client.invalidateQueries({ queryKey: ["data-source"] });
      void client.invalidateQueries({ queryKey: ["source-logs", id] });
      void client.invalidateQueries({ queryKey: FileKeys.all });
      close();
    } catch (e) {
      setError(sourceError(e));
    } finally {
      setBusy(false);
    }
  }
  function control(e: MouseEvent<HTMLButtonElement>) {
    void run(e.currentTarget.value);
  }
  function retry(log: SyncLog) {
    void run("retry", log);
  }
  const targets = entry.target_folder_id || entry.kb_ids?.length;
  const next = entry.next_sync_at
    ? new Date(entry.next_sync_at).toLocaleString("zh-CN", { hour12: false })
    : "—";
  return (
    <article className="ks-connection">
      <div className="ks-card-title">
        <strong>{entry.name}</strong>
        <span data-status={status}>{states[status] ?? "未启动"}</span>
      </div>
      {entry.can_manage === false ? (
        <small>由连接创建人管理</small>
      ) : (
        <>
          <div className="ks-metrics">
            <span>
              目标目录　
              {entry.target_folder_id ? (
                <Link to={filesPath + "?parent_id=" + entry.target_folder_id}>
                  {entry.folder_name || "查看目录"}
                </Link>
              ) : (
                "未设置"
              )}
            </span>
            <span>已同步　{entry.managed_count ?? 0}</span>
            <span>
              知识库　
              {entry.kb_ids?.map((id) => entry.kb_names?.[id] || "未命名知识库").join("、") ||
                "未关联"}
            </span>
            <span>每 {entry.refresh_freq} 分钟</span>
            <span>下次执行　{next}</span>
          </div>
          <div className="ks-card-actions">
            <button value="edit" onClick={open} disabled={busy}>
              编辑
            </button>
            {status !== "1" && (
              <button value="schedule" onClick={control} disabled={busy || !targets}>
                {status === "2" ? "恢复同步" : status === "4" ? "重新同步" : "立即同步"}
              </button>
            )}
            {["1", "5"].includes(status) && (
              <button value="cancel" onClick={control} disabled={busy}>
                停止
              </button>
            )}
            <button value="logs" onClick={open}>
              同步日志
            </button>
            <button value="delete" onClick={open} disabled={busy}>
              删除连接
            </button>
          </div>
        </>
      )}
      {!modal && error && <p role="alert">{error}</p>}
      {modal === "edit" && (
        <SourceEditor source={entry.source} title={title} entry={entry} close={close} />
      )}
      {modal === "delete" && (
        <Dialog title="删除连接" busy={busy} close={close}>
          <p>确认删除「{entry.name}」？将停止后续同步，已同步的文件和知识库文档均会保留。</p>
          {error && <p role="alert">{error}</p>}
          <footer>
            <button disabled={busy} onClick={close}>
              取消
            </button>
            <button disabled={busy} value="delete" className="ks-primary" onClick={control}>
              确认删除
            </button>
          </footer>
        </Dialog>
      )}
      {modal === "logs" && (
        <Dialog title={entry.name + " · 同步日志"} busy={busy} close={close}>
          <div className="ks-tools">
            <select aria-label="任务状态" value={filter} onChange={change}>
              <option value="">全部状态</option>
              {Object.entries(states)
                .slice(1)
                .map(([v, label]) => (
                  <option key={v} value={v}>
                    {label}
                  </option>
                ))}
            </select>
            <button onClick={refresh}>刷新</button>
          </div>
          {(error || query.isError) && <p role="alert">{error || sourceError(query.error)}</p>}
          {query.isLoading ? (
            "读取中…"
          ) : query.data?.logs.length ? (
            query.data.logs.map((log) => (
              <LogRow key={log.id} log={log} busy={busy} retry={retry} />
            ))
          ) : (
            <p>暂无同步记录</p>
          )}
          {(query.data?.total ?? 0) > 10 && (
            <Pagination page={page} pageSize={10} setPage={setPage} total={query.data!.total} />
          )}
        </Dialog>
      )}
    </article>
  );
}
