import { api, readSession } from "../session";

export type SourceDetail = SourceEntry &
  SourceValues & { catalog_version?: number; timeout_secs: number; prune_freq: number };
export type SyncTarget = { id: string; name: string; action: string; document_id?: string };
export type SyncLog = {
  id: string;
  kb_id: string;
  kb_name: string;
  status: string;
  task_type: string;
  time_started?: string;
  update_date?: string;
  total_docs_indexed: number;
  new_docs_indexed: number;
  docs_removed_from_index: number;
  error_msg: string;
  error_count: number;
  sync_detail?: {
    skipped?: number;
    truncated?: number;
    items?: {
      action: string;
      name: string;
      size_bytes?: number;
      table?: string;
      database?: string;
      columns?: string;
      part?: number;
      row_count?: number;
      column_count?: number;
      error?: string;
      targets?: SyncTarget[];
    }[];
  };
};
export type SyncItem = NonNullable<NonNullable<SyncLog["sync_detail"]>["items"]>[number];

export type ParsedDocument = {
  id: string;
  ingestion_status: string;
  progress_msg?: string;
  latest_ingestion_event?: { message: string };
};

function documentsPath(kb: string) {
  return "/api/v1/datasets/" + encodeURIComponent(kb) + "/documents";
}

export async function syncDocuments(kb: string, ids: string[], signal: AbortSignal) {
  const params = new URLSearchParams({ page: "1", page_size: String(ids.length) });
  for (const id of ids) params.append("ids", id);
  const { docs } = await api<{ docs: ParsedDocument[] }>(
    documentsPath(kb) + "?" + params,
    { signal },
    readSession(),
  );
  return new Map(docs.map((doc) => [doc.id, doc]));
}

export async function parseSyncDocument(kb: string, id: string) {
  const result = await api<{ success_count: number }>(
    documentsPath(kb) + "/parse",
    { method: "POST", body: JSON.stringify({ document_ids: [id] }) },
    readSession(),
  );
  if (result.success_count !== 1) throw new Error("解析任务未提交，请检查文档状态后重试");
}
export function connector<T>(path: string, method = "GET", body?: object, signal?: AbortSignal) {
  return api<T>(
    "/api/v1/connectors" + path,
    { method, body: JSON.stringify(body), signal },
    readSession(),
  );
}
export function logs(id: string, page: number, status: string, signal: AbortSignal) {
  return connector<{ logs: SyncLog[]; total: number }>(
    "/" + id + "/logs?page=" + page + "&page_size=10&status=" + status,
    "GET",
    undefined,
    signal,
  );
}
export function sourceError(e: unknown) {
  return e instanceof Error ? e.message : "操作失败，请重试";
}
