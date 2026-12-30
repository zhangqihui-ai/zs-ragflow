import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  BookOpen,
  Ellipsis,
  FolderOpen,
  History,
  Link2,
  Pencil,
  RefreshCw,
  Square,
  Table2,
  Trash2,
} from "lucide-react";
import { useState, type MouseEvent, type ReactNode } from "react";
import { useWorkspaceReadOnly } from "../../../web/src/hooks/use-workspace-read-only";
import { DatabaseEditor } from "./database-editor";
import { engines, linkDB, selected, type Catalog } from "./database-model";
import { Associations, Dialog } from "./dialogs";
import { SourceEditor } from "./source-editor";
import { connector, sourceError } from "./external-api";
import { states, SyncLogKeys } from "./sync-history";
import { FileKeys } from "./files-api";
import { Link } from "react-router";
import { datasetFiles } from "../dataset-routes";
import { externalPath, filesPath } from "../library-routes";

function ConnectionAssociations({ entry, close }: { entry: SourceEntry; close: () => void }) {
  const client = useQueryClient();
  const { id, kb_names = {} } = entry;
  const kb_ids = entry.kb_ids ?? [];
  const database = engines.includes(entry.source);
  const missing = kb_ids.filter((key) => kb_names[key] === "");
  const [chosen, pick] = useState(() =>
    kb_ids
      .filter((key) => kb_names[key] !== "")
      .map((key) => ({
        id: key,
        name:
          kb_names[key] ||
          entry.linked_kbs?.find((kb) => kb.kb_id === key)?.kb_name ||
          "名称不可用",
      })),
  );
  const [busy, setBusy] = useState(false);
  const fileLinks = database
    ? []
    : (entry.linked_kbs ?? [])
        .filter((kb) => !kb_ids.includes(kb.kb_id) && !chosen.some((item) => item.id === kb.kb_id))
        .map((kb) => ({ id: kb.kb_id, name: kb.kb_name }));
  const [error, report] = useState("");
  const path = "/" + id + "/catalog";
  const catalog = useQuery({
    enabled: database,
    queryKey: SyncLogKeys.catalog(id),
    queryFn: ({ signal }) => connector<Catalog>(path, "GET", undefined, signal),
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
  const unchanged = chosen.length === kb_ids.length && chosen.every((kb) => kb_ids.includes(kb.id));
  const needsTarget = !database && !entry.target_folder_id && !chosen.length;
  async function save() {
    if (busy || unchanged || needsTarget || (database && (!catalog.data || catalog.data.read_only)))
      return;
    setBusy(true);
    report("");
    try {
      const ids = chosen.map((kb) => kb.id);
      if (database) {
        await connector(path, "PATCH", { ...catalog.data, refresh: false, kb_ids: ids });
        void client.invalidateQueries({ queryKey: SyncLogKeys.catalog(id), refetchType: "none" });
      } else {
        await connector("/" + id, "PATCH", {
          targets: { folder_id: entry.target_folder_id || "", kb_ids: ids },
          reschedule: entry.status !== "2",
        });
        void client.invalidateQueries({ queryKey: FileKeys.all });
      }
      void client.invalidateQueries({ queryKey: ["data-source"] });
      void client.invalidateQueries({ queryKey: SyncLogKeys.source(id) });
      close();
    } catch (e) {
      report(sourceError(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog title="关联知识库" close={close} busy={busy}>
      {database && catalog.isError ? (
        <p role="alert">{sourceError(catalog.error)}</p>
      ) : database && !catalog.data ? (
        <p>正在读取连接配置…</p>
      ) : database && catalog.data?.read_only ? (
        <p>当前连接仅允许查看。</p>
      ) : (
        <>
          <fieldset disabled={busy} className="ks-db-associations">
            <Associations
              chosen={chosen}
              setChosen={pick}
              fileLinks={fileLinks}
              replace
              connection
            />
          </fieldset>
          {missing.length > 0 && (
            <p className="ks-stale-link">
              有 {missing.length} 个知识库已不可用，保存时将移除失效关联。
            </p>
          )}
          {fileLinks.length > 0 && <p>文件关联在目录或文件中管理。点「＋」可设为直接同步目标。</p>}
          {database ? (
            <p>
              {chosen.length ? "保存后需手动恢复同步。" : "保存将解除全部关联，数据库将无法同步。"}
            </p>
          ) : (
            <p>
              {needsTarget
                ? "未设置目标目录，请至少选择一个知识库。"
                : entry.status === "2"
                  ? "保存后仍为停止状态。"
                  : "保存后重新调度同步。"}
            </p>
          )}
          {error && <p role="alert">{error}</p>}
          <footer>
            <button disabled={busy} onClick={close}>
              取消
            </button>
            <button
              className="ks-primary"
              disabled={busy || unchanged || needsTarget}
              onClick={save}
            >
              保存关联
            </button>
          </footer>
        </>
      )}
    </Dialog>
  );
}

export function ConnectionCard({
  entry,
  title,
  icon,
}: {
  entry: SourceEntry;
  title: string;
  icon?: ReactNode;
}) {
  const client = useQueryClient();
  const [modal, setModal] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const { id, status } = entry;
  const database = engines.includes(entry.source);
  const viewer =
    useWorkspaceReadOnly() || (database ? !entry.can_manage : entry.can_manage === false);
  function close() {
    setModal("");
    setError("");
  }
  function showModal(name: string) {
    setError("");
    setModal(name);
  }
  async function run(action: string) {
    setBusy(true);
    setError("");
    try {
      if (database && action === "schedule") {
        const cat = await connector<Catalog>("/" + id + "/catalog");
        if (cat.read_only) throw new Error("当前连接仅允许查看");
        if (
          !cat.query &&
          !cat.tables.some((t) => !t.missing && selected(cat.scope, cat.selected, t.name))
        ) {
          throw new Error("请先在数据表中启用需要同步的表");
        }
      }
      if (action === "delete") await connector("/" + id, "DELETE");
      else await connector("/" + id, "PATCH", { status: action });
      void client.invalidateQueries({ queryKey: ["data-source"] });
      void client.invalidateQueries({ queryKey: SyncLogKeys.source(id) });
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
  function edit() {
    showModal("edit");
  }
  function associate() {
    showModal("bind");
  }
  function confirmDelete() {
    showModal("delete");
  }
  function stop() {
    void run("cancel");
  }
  const targets = (!database && entry.target_folder_id) || entry.kb_ids?.length;
  const folderName = entry.folder_name || "查看目录";
  const linkedKBs =
    entry.linked_kbs ??
    entry.kb_ids
      ?.filter((id) => entry.kb_names?.[id] !== "")
      .map((kbId) => ({
        kb_id: kbId,
        kb_name: entry.kb_names?.[kbId] || "未命名知识库",
      })) ??
    [];
  const next = entry.next_sync_at
    ? new Date(entry.next_sync_at).toLocaleString("zh-CN", { hour12: false })
    : "—";
  return (
    <article className="ks-connection ks-connector-card">
      <div className="ks-card-title">
        <div className="ks-source-name">
          <div className="ks-database-engine" data-engine={entry.source}>
            {entry.source === "minio" ? (
              <img className="ks-minio-logo" src="/minio-logo.svg" alt="MinIO" />
            ) : (
              <>
                {icon}
                <span className="truncate">{title}</span>
              </>
            )}
          </div>
          {database ? (
            <Link
              to={linkDB(id)}
              className="ks-connector-link"
              aria-label={entry.name + " · 数据表"}
            >
              <strong className="truncate" title={entry.name}>
                {entry.name}
              </strong>
            </Link>
          ) : (
            <strong className="truncate" title={entry.name}>
              {entry.name}
            </strong>
          )}
        </div>
        <span data-status={status}>{states[status] ?? "未启动"}</span>
      </div>
      {viewer ? (
        <>
          <small>{database ? "只读结构" : "由连接创建人管理"}</small>
          {database && (
            <div className="ks-card-actions">
              <Link className="ks-database-view" to={linkDB(id, 1)}>
                <Table2 size={14} /> 查看表
              </Link>
            </div>
          )}
        </>
      ) : (
        <>
          <dl className="ks-external-metrics">
            {!database && (
              <div>
                <dt>目标目录</dt>
                <dd title={entry.target_folder_id ? folderName : undefined}>
                  {entry.target_folder_id ? (
                    <Link to={filesPath + "?parent_id=" + entry.target_folder_id}>
                      <span className="truncate">{folderName}</span>
                    </Link>
                  ) : (
                    "未设置"
                  )}
                </dd>
              </div>
            )}
            <div>
              <dt>已同步</dt>
              <dd>
                {entry.managed_count ?? 0} {database ? "个文档" : "个文件"}
              </dd>
            </div>
            <div>
              <dt>同步周期</dt>
              <dd>每 {entry.refresh_freq} 分钟</dd>
            </div>
            <div className={database ? "ks-next-execution" : undefined}>
              <dt>下次执行</dt>
              <dd>{next}</dd>
            </div>
            <div className="ks-external-kbs">
              <dt>
                知识库
                <span className="ks-kb-count">{linkedKBs.length}</span>
                <button
                  type="button"
                  className="ks-link-datasets"
                  aria-label={"关联知识库 · " + entry.name}
                  title="关联知识库"
                  disabled={busy}
                  onClick={associate}
                >
                  <Link2 size={14} aria-hidden="true" />
                  关联
                </button>
              </dt>
              <dd>
                {linkedKBs.length ? (
                  <div className="ks-kb-list">
                    {linkedKBs.map((kb) => (
                      <Link
                        key={kb.kb_id}
                        className="ks-kb-tag"
                        to={datasetFiles(kb.kb_id)}
                        title={"进入知识库：" + kb.kb_name}
                      >
                        <BookOpen size={14} aria-hidden="true" />
                        <span>{kb.kb_name}</span>
                      </Link>
                    ))}
                  </div>
                ) : (
                  <span className="ks-kb-empty">未关联</span>
                )}
              </dd>
            </div>
          </dl>
          <div className="ks-card-actions">
            <button
              className="ks-external-sync"
              value="schedule"
              onClick={control}
              disabled={busy || !targets || status === "1"}
              title={!targets && database ? "请先点击「知识库」旁的链接图标关联知识库" : undefined}
            >
              <RefreshCw size={14} />
              {status === "1"
                ? "同步中"
                : status === "2"
                  ? "恢复同步"
                  : status === "4"
                    ? "重新同步"
                    : "立即同步"}
            </button>
            <Link to={database ? linkDB(id, 2) : externalPath + "?id=" + encodeURIComponent(id)}>
              <History size={14} />
              同步日志
            </Link>
            {database && (
              <Link to={linkDB(id, 1)}>
                <Table2 size={14} /> 查看表
              </Link>
            )}
            {!database && entry.target_folder_id && (
              <Link to={filesPath + "?parent_id=" + entry.target_folder_id}>
                <FolderOpen size={14} /> 查看目录
              </Link>
            )}
            <DropdownMenu>
              <DropdownMenuTrigger className="ks-external-more" title="更多操作">
                <Ellipsis size={17} />
                <span className="sr-only">更多操作</span>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="ks-external-menu">
                <DropdownMenuItem onSelect={edit} disabled={busy}>
                  <Pencil size={14} />
                  编辑连接
                </DropdownMenuItem>
                {["1", "5"].includes(status) && (
                  <DropdownMenuItem onSelect={stop} disabled={busy}>
                    <Square size={14} />
                    停止同步
                  </DropdownMenuItem>
                )}
                <DropdownMenuItem
                  className="ks-external-delete"
                  onSelect={confirmDelete}
                  disabled={busy}
                >
                  <Trash2 size={14} />
                  删除连接
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        </>
      )}
      {!modal && error && <p role="alert">{error}</p>}
      {modal === "bind" && !viewer && <ConnectionAssociations entry={entry} close={close} />}
      {modal === "edit" &&
        !viewer &&
        (database ? (
          <DatabaseEditor source={entry.source} entry={entry} close={close} />
        ) : (
          <SourceEditor source={entry.source} title={title} entry={entry} close={close} />
        ))}
      {modal === "delete" && !viewer && (
        <Dialog title="删除连接" busy={busy} close={close}>
          <p>
            确认删除「{entry.name}」？
            {database
              ? "将停止后续同步并解除知识库关联。"
              : "将停止后续同步，已同步的文件和知识库文档均会保留。"}
          </p>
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
    </article>
  );
}
