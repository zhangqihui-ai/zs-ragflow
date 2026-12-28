import { useCallback, useState } from "react";

type SyncLogItem = {
  name: string;
  table?: string;
  database?: string;
  action: string;
  row_count?: number;
  column_count?: number;
  columns?: string;
  part?: number;
  size_bytes?: number;
};

type SyncLogDetail = {
  skipped?: number;
  truncated?: number;
  items?: SyncLogItem[];
};

type DataSourceLogRow = {
  status?: string;
  task_type?: string;
  error_msg?: string;
  error_count?: number;
  docs_removed_from_index?: number;
  total_docs_indexed?: number;
  new_docs_indexed?: number;
  prune_freq?: number | string;
  refresh_freq?: number | string;
  time_started?: string;
  sync_detail?: SyncLogDetail;
};

const ActionLabels: Record<string, string> = {
  added: "新增",
  updated: "更新",
  skipped: "跳过",
};

const DefaultVisibleItems = 3;

function formatDuration(seconds: number): string {
  const safeSeconds = Math.max(0, seconds);
  const hours = Math.floor(safeSeconds / 3600);
  const minutes = Math.floor((safeSeconds % 3600) / 60);
  const remainingSeconds = safeSeconds % 60;
  if (hours > 0) return `${hours}h ${minutes}m ${remainingSeconds}s`;
  if (minutes > 0) return `${minutes}m ${remainingSeconds}s`;
  return `${remainingSeconds}s`;
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function getTaskCountdownSeconds(row: DataSourceLogRow, now: number): number | null {
  const freqMinutes =
    row.task_type === "prune" ? Number(row.prune_freq || 0) : Number(row.refresh_freq || 0);
  const scheduledAt = row.time_started ? new Date(row.time_started).getTime() : 0;
  if (!freqMinutes || !scheduledAt) return null;
  return Math.ceil((scheduledAt + freqMinutes * 60 * 1000 - now) / 1000);
}

function buildItemMeta(item: SyncLogItem): string {
  const parts: string[] = [];
  if (item.part && item.part > 0) parts.push(`第 ${item.part} 片`);
  if (item.row_count && item.row_count > 0) parts.push(`${item.row_count} 行`);
  if (item.column_count && item.column_count > 0) parts.push(`${item.column_count} 列`);
  if (item.size_bytes && item.size_bytes > 0) parts.push(formatBytes(item.size_bytes));
  return parts.join(" · ");
}

function DataSourceLogSummary({ row }: { row: DataSourceLogRow }) {
  const [expanded, setExpanded] = useState(false);
  const handleToggle = useCallback(() => {
    setExpanded((prev) => !prev);
  }, []);

  const added = row.new_docs_indexed || 0;
  const changed = row.total_docs_indexed || 0;
  const updated = Math.max(0, changed - added);
  const errorCount = row.error_count || 0;
  const detail = row.sync_detail;
  const skipped = detail?.skipped || 0;
  const items = detail?.items ?? [];
  const truncated = detail?.truncated || 0;
  const hasDetail = Boolean(detail);
  const total = hasDetail ? added + updated + skipped : changed;

  const visibleItems = expanded ? items : items.slice(0, DefaultVisibleItems);
  const canToggle = items.length > DefaultVisibleItems;

  return (
    <div className="ds-log-summary">
      <div className="ds-log-summary-counts">
        {hasDetail
          ? `共 ${total} 项（新增 ${added}，更新 ${updated}，跳过 ${skipped}，错误 ${errorCount}）`
          : `共 ${total} 项（新增 ${added}，更新 ${updated}，错误 ${errorCount}）`}
      </div>

      {items.length > 0 && (
        <ul className="ds-log-detail-list">
          {visibleItems.map((item, index) => {
            const meta = buildItemMeta(item);
            const actionLabel = ActionLabels[item.action] ?? item.action;
            return (
              <li key={`${item.name}-${item.part ?? 0}-${index}`} className="ds-log-detail-item">
                <div className="ds-log-detail-row">
                  <span className="ds-log-detail-badge" data-action={item.action}>
                    {actionLabel}
                  </span>
                  <span className="ds-log-detail-name" title={item.name}>
                    {item.name}
                  </span>
                  {meta && <span className="ds-log-detail-meta">{meta}</span>}
                </div>
                {item.columns && (
                  <div className="ds-log-detail-columns" title={item.columns}>
                    字段：{item.columns}
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      )}

      {(canToggle || truncated > 0) && (
        <div className="ds-log-detail-footer">
          {canToggle && (
            <button type="button" className="ds-log-detail-toggle" onClick={handleToggle}>
              {expanded ? "收起" : `展开全部 ${items.length} 项`}
            </button>
          )}
          {truncated > 0 && <span className="ds-log-detail-meta">另有 {truncated} 项未展示</span>}
        </div>
      )}
    </div>
  );
}

export function getSummary(row: DataSourceLogRow, now: number) {
  if (row.status === "5") {
    const remainingSeconds = getTaskCountdownSeconds(row, now);
    if (remainingSeconds === null) return "";
    return <span className="tabular-nums">Task starts in {formatDuration(remainingSeconds)}</span>;
  }
  if (row.status === "1") {
    return row.task_type === "prune" ? "Prune in progress" : "Sync in progress";
  }
  if (row.status === "4") {
    return row.error_msg || "Task failed";
  }
  if (row.status === "2") {
    return "";
  }
  if (row.task_type === "prune") {
    return `deleted=${row.docs_removed_from_index || 0}, error=${row.error_count || 0}`;
  }
  return <DataSourceLogSummary row={row} />;
}
