import { RAGFlowAvatar } from "@/components/ragflow-avatar";
import { BookOpen, ChevronRight, UserRound, Ellipsis, FileText } from "lucide-react";
import type { CSSProperties, MouseEvent, ReactNode } from "react";
import { parserLabel } from "./parser-picker";
import type { DatasetAction, ParserCatalog } from "./dataset-dialog";
import type { DatasetRow } from "./datasets-api";
import {
  CompilationAvatar,
  builtinPipelineAppearance,
  compilationAppearance,
} from "./settings/compilation-appearance";

import "./dataset-group-toggle.css";

export type DatasetView = "cards" | "list";

const number = new Intl.NumberFormat("zh-CN");
const dateTime = new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short" });
const compactDateTime = new Intl.DateTimeFormat("sv-SE", {
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
});
const statuses: Record<string, string> = {
  empty: "暂无文档",
  ready: "已完成",
  running: "解析中",
  failed: "解析失败",
  pending: "待解析",
  unknown: "未知",
};
const graphPipeline =
  /图谱|(?:^|[\s_-])(?:knowledge[\s_-]*graph|graph[\s_-]*rag|graph)(?:$|[\s_-])/i;

function parserName(dataset: DatasetRow, catalog: ParserCatalog | null, pipelineName?: string) {
  if (dataset.pipeline_id) return pipelineName || "数据管道";
  const id = dataset.parser_id === "naive" ? "general" : dataset.parser_id;
  const match = catalog?.builtins.find((parser) => parser.id === id);
  return match ? parserLabel(match) : id || "未配置";
}

function DatasetStatus({ summary }: { summary: DatasetRow["parsing_summary"] }) {
  const status = summary?.status ?? "unknown";
  const detail =
    summary &&
    "已完成 " +
      summary.completed +
      " · 解析中 " +
      summary.running +
      " · 失败 " +
      summary.failed +
      " · 待解析 " +
      summary.pending;
  return (
    <span className="dataset-status" data-status={status} title={detail}>
      <i />
      {statuses[status] || statuses.unknown}
    </span>
  );
}

function DatasetActions({
  dataset,
  onAction,
}: {
  dataset: DatasetRow;
  onAction?: (action: DatasetAction) => void;
}) {
  const mask = dataset.operator_permission ?? 8;
  const canEdit = (mask & (2 | 8)) !== 0;
  const canManage = (mask & (4 | 8)) !== 0;
  if (!onAction || (!canEdit && !canManage)) return null;

  return (
    <details className="dataset-row-actions">
      <summary className="icon-button" aria-label={dataset.name + "的操作"} title="更多操作">
        <Ellipsis size={16} />
      </summary>
      <div className="panel">
        {canEdit && (
          <button
            className="nav-link"
            onClick={(event) => {
              event.currentTarget.closest("details")?.removeAttribute("open");
              onAction({ kind: "edit", dataset, canChangePermission: canManage });
            }}
          >
            修改
          </button>
        )}

        {canManage && (
          <button
            className="nav-link"
            onClick={(event) => {
              event.currentTarget.closest("details")?.removeAttribute("open");
              onAction({ kind: "delete", dataset });
            }}
          >
            删除
          </button>
        )}
      </div>
    </details>
  );
}

function UpdateTime({ value, compact = false }: { value: Date | null; compact?: boolean }) {
  return value ? (
    <time dateTime={value.toISOString()} title={compact ? dateTime.format(value) : undefined}>
      {compact ? compactDateTime.format(value).replaceAll("-", "/") : dateTime.format(value)}
    </time>
  ) : (
    "—"
  );
}

function openDatasetRow(
  event: MouseEvent<HTMLTableRowElement>,
  href: string,
  onOpen: (href: string) => void,
) {
  if (!(event.target instanceof Element) || event.target.closest("a, button, details")) return;
  if (
    event.metaKey ||
    event.ctrlKey ||
    event.shiftKey ||
    event.altKey ||
    window.getSelection()?.type === "Range"
  )
    return;
  onOpen(href);
}

export function DatasetGroupToggle({
  title,
  count,
  expanded,
  onToggle,
}: {
  title: string;
  count: number | undefined;
  expanded: boolean;
  onToggle: () => void;
}) {
  return (
    <button
      className="dataset-group-toggle"
      type="button"
      aria-expanded={expanded}
      onClick={onToggle}
      title={title}
    >
      <ChevronRight size={15} aria-hidden="true" />
      <span className="dataset-truncate">{title}</span>
      <span title="符合当前筛选条件的知识库总数">{count ?? "—"}</span>
    </button>
  );
}

function DatasetIcon() {
  return (
    <span className="dataset-row-icon">
      <BookOpen size={16} aria-hidden="true" />
    </span>
  );
}

function SharedDepartments({ dataset }: { dataset: DatasetRow }) {
  if (dataset.permission !== "department") return null;
  const names = dataset.department_names?.length ? dataset.department_names : ["部门共享"];
  return (
    <div className="dataset-departments" role="list" aria-label="共享部门">
      {names.map((name, index) => (
        <span
          className="dataset-truncate"
          role="listitem"
          key={dataset.department_ids?.[index] ?? index}
          title={name}
        >
          {name}
        </span>
      ))}
    </div>
  );
}

function ContentType({ name }: { name: string }) {
  return (
    <span className="dataset-truncate dataset-type-badge" title={name}>
      {name}
    </span>
  );
}

export function DatasetTable({ children }: { children: ReactNode }) {
  return (
    <div className="panel dataset-table-scroll" role="region" aria-label="知识库列表" tabIndex={0}>
      <table className="dataset-table" aria-label="知识库列表">
        <colgroup>
          <col />
          <col className="dataset-type-column" />
          <col className="dataset-docs-column" />
          <col className="dataset-status-column" />
          <col className="dataset-author-column" />
          <col className="dataset-model-column" />
          <col className="dataset-date-column" />
          <col className="dataset-actions-column" />
        </colgroup>
        <thead>
          <tr>
            <th scope="col">知识库名称</th>
            <th scope="col">内容类型</th>
            <th scope="col">文档数量</th>
            <th scope="col">解析状态</th>
            <th scope="col">创建人</th>
            <th scope="col">嵌入模型</th>
            <th scope="col">更新时间</th>
            <th scope="col">操作</th>
          </tr>
        </thead>
        {children}
      </table>
    </div>
  );
}

export function DatasetViews({
  view,
  rows,
  catalog,
  detailHref,
  onOpen,
  onAction,
}: {
  view: DatasetView;
  rows: DatasetRow[];
  catalog: ParserCatalog | null;
  detailHref: (id: string) => string;
  onOpen: (href: string) => void;
  onAction?: (action: DatasetAction) => void;
}) {
  const items = rows.map((dataset) => {
    const updated = dataset.update_time ?? dataset.update_date;
    const date = updated == null ? null : new Date(updated);
    const pipeline = dataset.pipeline_id
      ? catalog?.pipelines.find(({ id }) => id === dataset.pipeline_id)
      : undefined;
    const parser = parserName(dataset, catalog, pipeline?.name);
    const pipelineType = graphPipeline.test(
      [dataset.pipeline_id, dataset.parser_id, parser].filter(Boolean).join(" "),
    )
      ? "graph"
      : dataset.pipeline_id || dataset.parser_id
        ? "pipeline"
        : "unconfigured";
    const appearance = dataset.pipeline_id
      ? compilationAppearance(pipeline?.compilation_kind ?? "")
      : builtinPipelineAppearance(dataset.parser_id);
    const model = dataset.embedding_model_name || dataset.embedding_model || "未配置";
    return {
      dataset,
      pipeline,
      appearance,
      colors:
        appearance &&
        ({ "--pipeline-from": appearance.from, "--pipeline-to": appearance.to } as CSSProperties),
      href: detailHref(dataset.id),
      model,
      modelLabel: model.split(/@|__/)[0] || model,
      parser,
      pipelineType,
      documents: number.format(dataset.parsing_summary?.total ?? dataset.document_count ?? 0),
      date: date && Number.isFinite(date.getTime()) ? date : null,
    };
  });

  if (view === "cards") {
    return (
      <ul className="dataset-grid" aria-label="知识库卡片">
        {items.map(
          ({
            dataset,
            href,
            model,
            modelLabel,
            parser,
            colors,
            pipelineType,
            documents,
            date,
            appearance,
            pipeline,
          }) => (
            <li
              className="panel dataset-card"
              key={dataset.id}
              data-pipeline-type={pipelineType}
              style={colors}
            >
              <a className="dataset-card-link" href={href} aria-label={dataset.name}>
                <div className="dataset-card-heading">
                  {appearance ? (
                    <CompilationAvatar appearance={appearance} />
                  ) : pipeline ? (
                    <RAGFlowAvatar
                      className="dataset-pipeline-avatar"
                      name={pipeline.name}
                      avatar={pipeline.avatar}
                      aria-hidden="true"
                    />
                  ) : (
                    <DatasetIcon />
                  )}
                  <div className="dataset-card-title">
                    <h2 className="dataset-truncate" title={dataset.name}>
                      {dataset.name}
                    </h2>
                    {dataset.description?.trim() && (
                      <p className="dataset-truncate" title={dataset.description}>
                        {dataset.description}
                      </p>
                    )}
                  </div>
                </div>
                <div className="dataset-card-line">
                  <ContentType name={parser} />
                  <DatasetStatus summary={dataset.parsing_summary} />
                </div>
                <SharedDepartments dataset={dataset} />
                <div className="dataset-card-line dataset-card-meta">
                  <span className="dataset-count">
                    <FileText size={14} aria-hidden="true" />
                    {documents} 份文档
                  </span>
                  <span
                    className="dataset-creator"
                    title={"创建人 · " + (dataset.creator_nickname || "—")}
                  >
                    <UserRound size={14} aria-hidden="true" />
                    <span className="dataset-truncate">
                      创建人 {dataset.creator_nickname || "—"}
                    </span>
                  </span>
                </div>
                <div className="dataset-card-line dataset-card-footer">
                  <span className="dataset-truncate" title={"嵌入模型 · " + model}>
                    {modelLabel}
                  </span>
                  <UpdateTime value={date} compact />
                </div>
              </a>
              <DatasetActions dataset={dataset} onAction={onAction} />
            </li>
          ),
        )}
      </ul>
    );
  }

  return (
    <>
      {items.map(
        ({ dataset, href, model, modelLabel, parser, documents, date, colors, pipelineType }) => (
          <tr
            key={dataset.id}
            style={colors}
            data-pipeline-type={pipelineType}
            onClick={(event) => openDatasetRow(event, href, onOpen)}
          >
            <th scope="row">
              <div className="dataset-row-name">
                <DatasetIcon />
                <div>
                  <a className="dataset-truncate" href={href} title={dataset.name}>
                    {dataset.name}
                  </a>
                  {dataset.description?.trim() && (
                    <span className="dataset-truncate" title={dataset.description}>
                      {dataset.description}
                    </span>
                  )}
                  <SharedDepartments dataset={dataset} />
                </div>
              </div>
            </th>
            <td>
              <ContentType name={parser} />
            </td>
            <td className="dataset-documents">{documents}</td>
            <td>
              <DatasetStatus summary={dataset.parsing_summary} />
            </td>
            <td>
              <span className="dataset-truncate" title={dataset.creator_nickname}>
                {dataset.creator_nickname || "—"}
              </span>
            </td>
            <td>
              <span className="dataset-truncate" title={model}>
                {modelLabel}
              </span>
            </td>
            <td>
              <UpdateTime value={date} compact />
            </td>
            <td>
              <DatasetActions dataset={dataset} onAction={onAction} />
            </td>
          </tr>
        ),
      )}
    </>
  );
}
