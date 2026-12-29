import { FileIcon } from "@/components/icon-font";
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  BookOpen,
  Download,
  Eye,
  FolderInput,
  Link2,
  Pencil,
  Trash2,
  X,
} from "lucide-react";
import { useLayoutEffect, useRef, useState, type ChangeEvent, type MouseEvent } from "react";
import { Link } from "react-router";
import { isSupportedPreviewDocumentType, getExtension } from "@/utils/document-util";
import { datasetFiles } from "../dataset-routes";
import { Pagination } from "../pagination";
import { filesPath, skillsPath } from "../library-routes";
import { download, protectedEntry, type Entry, type FilePage } from "./files-api";
import type { Action, Operation } from "./dialogs";

const SortFields = { name: "文件名称", create_time: "上传日期", size: "大小" };
const Icons = {
  link: Link2,
  move: FolderInput,
  rename: Pencil,
  delete: Trash2,
  download: Download,
};
const Names = {
  link: "关联知识库",
  move: "移动",
  rename: "重命名",
  delete: "删除",
  download: "下载原文件",
};
const Editable = ["link", "move", "rename"] as const;
type Command = keyof typeof Icons;
type Props = {
  data: FilePage;
  scroll: { query: string; top: number };
  readOnly: boolean;
  open: (op: Operation) => void;
  params: URLSearchParams;
  update: (values: Record<string, string>) => void;
  report: (error: string) => void;
};
const SourcePrefixes: Record<string, string> = {
  minio: "MinIO",
  s3: "S3",
  github: "GitHub",
  gitlab: "GitLab",
  feishu_wiki: "飞书",
  confluence: "Confluence",
  outlook: "Outlook",
  imap: "IMAP",
  rest_api: "REST API",
};
function sourceLabel(row: Entry) {
  if (protectedEntry(row)) return "系统保护";
  const prefix = row.connector_source ? SourcePrefixes[row.connector_source] : "";
  if (row.connector_name) {
    return prefix ? `${prefix} · ${row.connector_name}` : row.connector_name;
  }
  if (row.source_type === "external") return "外部同步";
  return row.source_type || (row.type === "folder" ? "文件夹" : "本地上传");
}
function bytes(size: number) {
  if (!size) return "0 B";
  const unit = Math.min(4, Math.max(0, Math.floor(Math.log(size) / Math.log(1024))));
  return Number((size / 1024 ** unit).toFixed(1)) + " " + ["B", "KB", "MB", "GB", "TB"][unit];
}
export function FileList({ data, readOnly, open, params, update, report, scroll }: Props) {
  const [checked, setChecked] = useState<string[]>([]);
  const all = useRef<HTMLInputElement>(null);
  const viewport = useRef<HTMLDivElement>(null);
  const query = params.toString();
  useLayoutEffect(() => {
    const el = viewport.current!;
    if (scroll.query === query) el.scrollTop = scroll.top;
    return () => {
      scroll.query = query;
      scroll.top = el.scrollTop;
    };
  }, [scroll, query]);
  const available = data.files.filter((row) => !protectedEntry(row));
  const selected = available.filter((row) => checked.includes(row.id));
  const full = selected.length > 0 && selected.length === available.length;
  useLayoutEffect(() => {
    if (all.current) all.current.indeterminate = !!selected.length && !full;
  }, [selected.length, full]);
  function toggleAll() {
    setChecked(full ? [] : available.map((x) => x.id));
  }
  function clear() {
    setChecked([]);
  }
  function toggle(e: ChangeEvent<HTMLInputElement>) {
    const { value, checked } = e.target;
    setChecked((old) => (checked ? [...old, value] : old.filter((id) => id !== value)));
  }
  function run(event: MouseEvent<HTMLButtonElement>) {
    const { value, dataset } = event.currentTarget;
    const rows = dataset.id ? data.files.filter((x) => x.id === dataset.id) : selected;
    if (!rows.length) return;
    if (value === "download") void download(rows[0]).catch((err) => report(err.message));
    else open({ action: value as Action, rows });
  }
  function button(action: Command, row?: Entry) {
    const Icon = Icons[action];
    return (
      <button
        key={action}
        title={Names[action]}
        aria-label={Names[action]}
        value={action}
        data-id={row?.id}
        onClick={run}
      >
        <Icon size={15} />
        {!row && Names[action]}
      </button>
    );
  }
  function sort(event: MouseEvent<HTMLButtonElement>) {
    const orderby = event.currentTarget.value;
    update({
      orderby,
      desc: String(params.get("orderby") === orderby && params.get("desc") === "false"),
      page: "1",
    });
  }
  function setPage(page: number) {
    update({ page: String(page) });
  }
  function resize(size: number) {
    update({ page_size: String(size), page: "1" });
  }
  function renderRow(row: Entry) {
    const folder = row.type === "folder";
    const lock = readOnly || protectedEntry(row);
    const ext = getExtension(row.name);
    const preview =
      "/document/" + encodeURIComponent(row.id) + "?resource=files&ext=" + encodeURIComponent(ext);
    const supported = !folder && isSupportedPreviewDocumentType(ext);
    const kbs = row.kbs_info ?? [];
    const sourceText = sourceLabel(row);
    const isSelected = selected.some((x) => x.id === row.id);
    const name = <span title={row.name}>{row.name}</span>;
    return (
      <tr key={row.id} data-selected={isSelected}>
        {!readOnly && (
          <td>
            <input
              type="checkbox"
              value={row.id}
              checked={isSelected}
              disabled={lock}
              aria-label={"选择 " + row.name}
              onChange={toggle}
            />
          </td>
        )}
        <td>
          <div className="ks-name">
            <FileIcon name={row.name} type={row.type} className="ks-entry-icon" />
            {folder ? (
              <Link
                to={
                  row.name.toLowerCase() === "skills"
                    ? skillsPath
                    : filesPath + "?folderId=" + encodeURIComponent(row.id)
                }
              >
                {name}
              </Link>
            ) : supported ? (
              <a target="_blank" rel="noreferrer" href={preview}>
                {name}
              </a>
            ) : (
              name
            )}
          </div>
        </td>
        <td>{new Date(row.create_time).toLocaleString("zh-CN", { hour12: false })}</td>
        <td>{folder ? "—" : bytes(row.size)}</td>
        <td>
          <span className="ks-source" title={sourceText}>
            {sourceText}
          </span>
        </td>
        <td>
          {kbs.length ? (
            <div className="ks-kb-list">
              {kbs.map((kb) => (
                <Link
                  key={kb.kb_id}
                  className="ks-kb-tag"
                  to={datasetFiles(kb.kb_id)}
                  title={"进入知识库：" + kb.kb_name}
                >
                  <BookOpen size={12} />
                  <span>{kb.kb_name}</span>
                </Link>
              ))}
            </div>
          ) : (
            <span className="ks-kb-empty">—</span>
          )}
        </td>
        <td>
          <div className="ks-actions">
            {!lock && Editable.map((x) => button(x, row))}
            {!folder && button("download", row)}
            {supported && (
              <a aria-label="预览" title="预览" target="_blank" rel="noreferrer" href={preview}>
                <Eye size={15} />
              </a>
            )}
            {!lock && button("delete", row)}
          </div>
        </td>
      </tr>
    );
  }
  return (
    <>
      {!!selected.length && !readOnly && (
        <div className="ks-bulk">
          <strong>已选 {selected.length} 项</strong>
          {button("move")}
          {button("link")}
          {button("delete")}
          <button onClick={clear}>
            <X size={15} />
            取消选择
          </button>
        </div>
      )}
      <div ref={viewport} className="ks-scroll">
        <table className="ks-file-table">
          <colgroup>
            {!readOnly && <col className="ks-col-check" />}
            <col className="ks-col-name" />
            <col className="ks-col-date" />
            <col className="ks-col-size" />
            <col className="ks-col-source" />
            <col className="ks-col-kb" />
            <col className="ks-col-actions" />
          </colgroup>
          <thead>
            <tr>
              {!readOnly && (
                <th>
                  <input
                    ref={all}
                    type="checkbox"
                    checked={full}
                    disabled={!available.length}
                    onChange={toggleAll}
                    aria-label="全选本页"
                  />
                </th>
              )}
              {Object.entries(SortFields).map(([key, name]) => {
                const Sort =
                  params.get("orderby") !== key
                    ? ArrowUpDown
                    : params.get("desc") === "false"
                      ? ArrowUp
                      : ArrowDown;
                return (
                  <th key={key}>
                    <button value={key} onClick={sort}>
                      {name}
                      <Sort size={14} />
                    </button>
                  </th>
                );
              })}
              <th>来源</th>
              <th>关联知识库</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>{data.files.map(renderRow)}</tbody>
        </table>
        {!data.files.length && (
          <p className="ks-empty">
            {params.get("keywords") ? "未找到匹配的文件" : "此目录暂无文件"}
          </p>
        )}
      </div>
      <Pagination
        page={Number(params.get("page"))}
        pageSize={Number(params.get("page_size"))}
        setPage={setPage}
        total={data.total}
        sizes={[10, 20, 50, 100]}
        onSizeChange={resize}
        unit="项"
        numbered
      />
    </>
  );
}
