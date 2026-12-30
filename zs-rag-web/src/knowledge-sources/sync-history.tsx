import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router";
import { datasetFiles } from "../dataset-routes";
import { BookOpen, ChevronRight, RefreshCw } from "lucide-react";
import { useState, type ChangeEvent } from "react";
import {
  logs,
  sourceError,
  parseSyncDocument,
  syncDocuments,
  type SyncLog,
  type SyncItem,
  type ParsedDocument,
} from "./external-api";
import { Pagination } from "../pagination";

export const SyncLogKeys = {
  documents: (kb: string) => ["sync-documents", kb] as const,
  batch: (kb: string, ids: string[]) => [...SyncLogKeys.documents(kb), ids] as const,
  catalog: (id: string) => ["db-catalog", id] as const,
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
const Actions: Record<string, string> = {
  added: "新增",
  updated: "更新",
  skipped: "跳过",
  error: "错误",
  removed: "移除",
  retained: "保留已有文档",
};
function KnowledgeBaseTag({ name }: { name: string }) {
  return (
    <span className="ks-kb-tag" title={"知识库：" + name}>
      <BookOpen size={13} aria-hidden />
      <span>
        <span className="sr-only">知识库：</span>
        {name}
      </span>
    </span>
  );
}

const ParseLabels: Record<string, string> = {
  UNSTART: "未解析",
  CREATED: "已创建",
  SCHEDULED: "排队中",
  RUNNING: "解析中",
  STOPPING: "停止中",
  STOPPED: "已停止",
  FAILED: "解析失败",
  COMPLETED: "解析完成",
};

function ParseState({ kb, doc }: { kb: string; doc: ParsedDocument }) {
  const client = useQueryClient();
  const parse = useMutation({
    mutationFn: () => parseSyncDocument(kb, doc.id),
    onSuccess: () => client.invalidateQueries({ queryKey: SyncLogKeys.documents(kb) }),
  });
  const state = doc.ingestion_status;
  function submit() {
    parse.mutate();
  }
  return (
    <div className="ks-parse-state">
      <span data-parse={state}>{ParseLabels[state] ?? state}</span>
      {["FAILED", "STOPPED", "UNSTART"].includes(state) && (
        <button type="button" disabled={parse.isPending} onClick={submit}>
          {parse.isPending ? "提交中…" : state === "UNSTART" ? "开始解析" : "重新解析"}
        </button>
      )}
      {state === "FAILED" && (
        <details>
          <summary>失败原因</summary>
          <p>
            {doc.latest_ingestion_event?.message || doc.progress_msg || "解析任务未返回错误信息"}
          </p>
        </details>
      )}
      {parse.isError && <p role="alert">{sourceError(parse.error)}</p>}
    </div>
  );
}

function FileResults({ log, items }: { log: SyncLog; items: SyncItem[] }) {
  const groups = new Map<string, Set<string>>();
  for (const item of items) {
    for (const target of item.targets ?? []) {
      if (!target.document_id) continue;
      if (!groups.has(target.id)) groups.set(target.id, new Set());
      groups.get(target.id)!.add(target.document_id);
    }
  }
  const batches = Array.from(groups, ([kb, ids]) => ({ kb, ids: [...ids] }));
  const results = useQueries({
    queries: batches.map(({ kb, ids }) => ({
      queryKey: SyncLogKeys.batch(kb, ids),
      queryFn: ({ signal }: { signal: AbortSignal }) => syncDocuments(kb, ids, signal),
      refetchInterval: 5000,
      retry: false,
      gcTime: 0,
    })),
  });
  const byKB = new Map(batches.map(({ kb }, index) => [kb, results[index]]));
  return items.map((item, index) => {
    const targets = item.targets?.length
      ? item.targets
      : log.kb_id
        ? [{ id: log.kb_id, name: log.kb_name, action: item.action, document_id: undefined }]
        : [];
    return (
      <div className="ks-file-result" key={index}>
        <div className="ks-file-result-head">
          <strong>{item.name}</strong>
          {item.size_bytes != null && <span>{item.size_bytes.toLocaleString()} B</span>}
          {!log.kb_id && <span>目录同步 · {Actions[item.action] ?? item.action}</span>}
        </div>
        {item.table && (
          <p>
            {[item.database, item.table].filter(Boolean).join(".")}{" "}
            {item.part ? "· 分片 " + item.part : ""}{" "}
            {item.row_count != null && "· " + item.row_count + " 行"}{" "}
            {item.column_count != null && "· " + item.column_count + " 列"} {item.columns}
          </p>
        )}
        {item.error && <p role="alert">{item.error}</p>}
        {!targets.length && <p>{item.error ? "知识库写入未完成" : "未记录知识库写入"}</p>}
        {targets.map((target) => {
          if (
            target.action === "retained" &&
            !target.document_id &&
            target.name === "已移出同步目录"
          )
            return <p key={target.id}>{target.name} · 保留已有文档</p>;
          const result = byKB.get(target.id);
          const doc = target.document_id && result?.data?.get(target.document_id);
          return (
            <div className="ks-log-destination" key={target.id}>
              <Link to={datasetFiles(target.id)}>
                <KnowledgeBaseTag name={target.name} />
              </Link>
              <span>知识库写入 · {Actions[target.action] ?? target.action}</span>
              {doc ? (
                <ParseState key={doc.id} kb={target.id} doc={doc} />
              ) : (
                <span>
                  {!target.document_id
                    ? "未记录文档 ID"
                    : result?.isError
                      ? sourceError(result.error)
                      : result?.isPending
                        ? "读取解析状态…"
                        : "文档已移除或不可见"}
                </span>
              )}
            </div>
          );
        })}
      </div>
    );
  });
}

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
  const [expanded, setExpanded] = useState(false);
  function toggle(event: React.SyntheticEvent<HTMLDetailsElement>) {
    setExpanded(event.currentTarget.open);
  }
  const completed = log.status === "3";
  const prune = log.task_type === "prune";
  const items = detail?.items ?? [];
  const changes = items.filter((item) =>
    [item.action, ...(item.targets ?? []).map((target) => target.action)].some(
      (action) => action !== "skipped" && action !== "retained",
    ),
  );
  const counts = [
    !prune && completed && log.new_docs_indexed > 0 && "新增 " + log.new_docs_indexed,
    !prune &&
      completed &&
      log.total_docs_indexed > log.new_docs_indexed &&
      "更新 " + (log.total_docs_indexed - log.new_docs_indexed),
    log.docs_removed_from_index > 0 && "移除 " + log.docs_removed_from_index,
    log.error_count > 0 && "错误 " + log.error_count,
  ].filter(Boolean);
  const summary =
    counts.join(" · ") || (changes.length ? "变更 " + changes.length : completed ? "无变更" : "");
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
      : null;
  function resume() {
    retry(log);
  }
  return (
    <details className="ks-log" data-status={log.status} onToggle={toggle}>
      <summary>
        <ChevronRight size={15} />
        <span className="ks-log-status">{states[log.status] ?? log.status}</span>
        <span className="ks-log-target">
          <strong>
            {prune ? "清理" : "同步"}
            {log.kb_id ? (
              <KnowledgeBaseTag name={log.kb_name || "未命名知识库"} />
            ) : (
              log.kb_name || "托管目录"
            )}
          </strong>
          {changes.length > 0 && (
            <span className="ks-log-preview">
              {changes
                .slice(0, 2)
                .map((item) => item.name)
                .join("、")}
              {changes.length > 2 && " 等 " + changes.length + " 项"}
            </span>
          )}
        </span>
        <span className="ks-log-summary">{summary}</span>
        <time>{log.status === "5" ? "等待调度" : start || log.update_date || "—"}</time>
      </summary>
      <div className="ks-log-body">
        {log.status === "5" && <p>任务执行后显示变更明细</p>}
        {["3", "4"].includes(log.status) && duration != null && Number.isFinite(duration) && (
          <p>耗时 {duration} 秒</p>
        )}
        {!!detail?.skipped && <p>跳过 {detail.skipped} 项</p>}
        {completed && !changes.length && (
          <p>{counts.length ? "本次仅记录统计数量，未保存变更明细" : "本次没有文件变更"}</p>
        )}
        {log.error_msg && <p role="alert">{log.error_msg}</p>}
        {log.status === "4" && log.task_type === "sync" && (
          <button type="button" disabled={busy} onClick={resume}>
            从断点重试
          </button>
        )}
        {expanded && items.length > 0 && <FileResults log={log} items={items} />}
        {!!detail?.truncated && <p>另有 {detail.truncated} 条明细未展示</p>}
      </div>
    </details>
  );
}

export function SyncHistory({
  children,
  id,
  busy,
  retry,
}: {
  children?: React.ReactNode;
  id: string;
  busy: boolean;
  retry: (log: SyncLog) => void;
}) {
  const [page, setPage] = useState(1);
  const [status, setStatus] = useState("");
  const query = useQuery({
    queryKey: SyncLogKeys.page(id, page, status),
    queryFn: async ({ signal }) => ({ ...(await logs(id, page, status, signal)), page, status }),
    placeholderData: (previous) => (previous?.status === status ? previous : undefined),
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
          <RefreshCw
            size={14}
            className={query.isPlaceholderData ? "motion-safe:animate-spin" : undefined}
          />
          刷新
        </button>
        {children}
        {query.isPlaceholderData && (
          <span className="sr-only" role="status">
            正在加载第 {page} 页…
          </span>
        )}
      </div>
      <div
        className="ks-log-list"
        key={status + ":" + query.data?.page}
        aria-busy={query.isPlaceholderData}
      >
        {query.isError ? (
          <p role="alert">{sourceError(query.error)}</p>
        ) : !query.data ? (
          <p role="status">正在加载…</p>
        ) : query.data.logs?.length ? (
          query.data.logs.map((log) => (
            <LogRow key={log.id} log={log} busy={busy || query.isPlaceholderData} retry={retry} />
          ))
        ) : (
          <p className="ks-empty">暂无同步日志</p>
        )}
      </div>
      {!!query.data?.total && (
        <Pagination
          page={query.data.page}
          disabled={query.isPlaceholderData}
          pageSize={10}
          setPage={setPage}
          total={query.data.total}
        />
      )}
    </section>
  );
}
