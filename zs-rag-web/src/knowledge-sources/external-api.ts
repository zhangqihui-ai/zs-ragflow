import { api, readSession } from "../session";

export type SourceDetail = SourceEntry &
  SourceValues & { catalog_version?: number; timeout_secs: number; prune_freq: number };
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
      columns?: string;
      part?: number;
      row_count?: number;
      column_count?: number;
      targets?: { id: string; name: string; action: string }[];
    }[];
  };
};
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
