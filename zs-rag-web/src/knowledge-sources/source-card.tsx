import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useQueryClient } from "@tanstack/react-query";
import { Ellipsis, History, Pencil, RefreshCw, Square, Trash2 } from "lucide-react";
import { useState, type MouseEvent } from "react";
import { Dialog } from "./dialogs";
import { SourceEditor } from "./source-editor";
import { connector, sourceError } from "./external-api";
import { states, SyncLogKeys } from "./sync-history";
import { FileKeys } from "./files-api";
import { Link } from "react-router";
import { externalPath, filesPath } from "../library-routes";

export function ExternalCard({ entry, title }: { entry: SourceEntry; title: string }) {
  const client = useQueryClient();
  const [modal, setModal] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const { id, status } = entry;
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
  function confirmDelete() {
    showModal("delete");
  }
  function stop() {
    void run("cancel");
  }
  const targets = entry.target_folder_id || entry.kb_ids?.length;
  const folderName = entry.folder_name || "查看目录";
  const knowledgeBases =
    entry.kb_ids?.map((id) => entry.kb_names?.[id] || "未命名知识库").join("、") || "未关联";
  const next = entry.next_sync_at
    ? new Date(entry.next_sync_at).toLocaleString("zh-CN", { hour12: false })
    : "—";
  return (
    <article className="ks-connection ks-external-card">
      <div className="ks-card-title">
        <div className="ks-source-name">
          {entry.source === "minio" && (
            <img className="ks-minio-logo" src="/minio-logo.svg" alt="MinIO" />
          )}
          <strong className="truncate" title={entry.name}>
            {entry.name}
          </strong>
        </div>
        <span data-status={status}>{states[status] ?? "未启动"}</span>
      </div>
      {entry.can_manage === false ? (
        <small>由连接创建人管理</small>
      ) : (
        <>
          <dl className="ks-external-metrics">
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
            <div>
              <dt>已同步</dt>
              <dd>{entry.managed_count ?? 0} 个文件</dd>
            </div>
            <div>
              <dt>知识库</dt>
              <dd className="truncate" title={knowledgeBases}>
                {knowledgeBases}
              </dd>
            </div>
            <div>
              <dt>同步周期</dt>
              <dd>每 {entry.refresh_freq} 分钟</dd>
            </div>
            <div className="ks-external-next">
              <dt>下次执行</dt>
              <dd>{next}</dd>
            </div>
          </dl>
          <div className="ks-card-actions">
            {status !== "1" && (
              <button
                className="ks-external-sync"
                value="schedule"
                onClick={control}
                disabled={busy || !targets}
              >
                <RefreshCw size={14} />
                {status === "2" ? "恢复同步" : status === "4" ? "重新同步" : "立即同步"}
              </button>
            )}
            <Link to={externalPath + "?id=" + encodeURIComponent(id)}>
              <History size={14} />
              同步日志
            </Link>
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
    </article>
  );
}
