import { FileIcon } from "@/components/icon-font";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { BookOpen, ChevronRight, Plus, Search, Upload, X } from "lucide-react";
import {
  useEffect,
  useRef,
  useState,
  type ChangeEvent,
  type FormEvent,
  type DragEvent,
  type MouseEvent,
  type PropsWithChildren,
} from "react";
import { Pagination } from "../pagination";
import {
  createFolder,
  datasets,
  droppedFiles,
  FileKeys,
  folders,
  linkFiles,
  moveFiles,
  removeFiles,
  uploadFiles,
  type Entry,
  type PendingFile,
} from "./files-api";

export function Dialog({
  title,
  close,
  children,
  busy,
}: PropsWithChildren<{ title: string; close: () => void; busy?: boolean }>) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = ref.current!;
    el.showModal();
    return () => el.close();
  }, []);
  function cancel(event: React.SyntheticEvent) {
    event.preventDefault();
    if (!busy) close();
  }
  return (
    <dialog className="ks-modal" aria-label={title} ref={ref} onCancel={cancel}>
      <header>
        <h2>{title}</h2>
        <button type="button" aria-label="关闭" disabled={busy} onClick={close}>
          <X size={17} />
        </button>
      </header>
      {children}
    </dialog>
  );
}

const Labels = {
  create: "新建文件夹",
  rename: "重命名",
  move: "移动到",
  link: "关联知识库",
  delete: "删除",
  upload: "上传文件",
};
export type Action = keyof typeof Labels;
export type Operation = { action: Action; rows: Entry[]; queue?: PendingFile[] };
type Target = Pick<Entry, "id" | "name">;

export function Destination({
  path,
  setPath,
  rows,
}: {
  path: Target[];
  setPath: (value: Target[]) => void;
  rows: Entry[];
}) {
  const id = path[path.length - 1].id;
  const query = useQuery({
    queryKey: FileKeys.folders(id),
    queryFn: ({ signal }) => folders(id, signal),
  });
  function navigate(event: MouseEvent<HTMLButtonElement>) {
    const dest = event.currentTarget.value;
    const index = path.findIndex((x) => x.id === dest);
    if (index >= 0) setPath(path.slice(0, index + 1));
    else setPath([...path, query.data!.find((x) => x.id === dest)!]);
  }
  return (
    <>
      <div className="ks-crumb">
        {path.map((x) => (
          <button key={x.id} value={x.id} onClick={navigate} type="button">
            {x.name}
            <ChevronRight size={14} />
          </button>
        ))}
      </div>
      <div className="ks-options">
        {query.isLoading
          ? "正在加载…"
          : query.isError
            ? "目录加载失败"
            : !query.data?.length
              ? "此目录下没有子文件夹"
              : query.data.map((x) => (
                  <button
                    key={x.id}
                    value={x.id}
                    type="button"
                    onClick={navigate}
                    disabled={rows.some((r) => r.id === x.id)}
                  >
                    <FileIcon name={x.name} type="folder" className="ks-entry-icon" />
                    {x.name}
                  </button>
                ))}
      </div>
    </>
  );
}

export function Associations({
  chosen,
  setChosen,
  replace,
  sourceTargets,
  connection,
  fileLinks = [],
}: {
  chosen: Target[];
  setChosen: (rows: Target[]) => void;
  replace: boolean;
  sourceTargets?: boolean;
  connection?: boolean;
  fileLinks?: Target[];
}) {
  const [word, setWord] = useState("");
  const [page, setPage] = useState(1);
  const query = useQuery({
    queryKey: FileKeys.datasets(word, page),
    queryFn: ({ signal }) => datasets(word, page, signal),
  });
  function search(e: ChangeEvent<HTMLInputElement>) {
    setWord(e.target.value);
    setPage(1);
  }
  function toggle(e: ChangeEvent<HTMLInputElement>) {
    const id = e.target.value;
    if (linkedFiles.has(id)) return;
    setChosen(
      e.target.checked
        ? [...chosen, query.data!.rows.find((x) => x.id === id)!]
        : chosen.filter((x) => x.id !== id),
    );
  }
  function remove(e: MouseEvent<HTMLButtonElement>) {
    setChosen(chosen.filter((x) => x.id !== e.currentTarget.value));
  }
  function addTarget(e: MouseEvent<HTMLButtonElement>) {
    const target = fileLinks.find((x) => x.id === e.currentTarget.value);
    if (target) setChosen([...chosen, target]);
  }
  const selectedCount = chosen.length + fileLinks.length;
  const linkedFiles = new Set(fileLinks.map((item) => item.id));
  return (
    <>
      {connection ? (
        <div className="ks-association-title">
          已选知识库 <span>{selectedCount}</span>
        </div>
      ) : (
        <p>
          {sourceTargets
            ? "仅选目录也可同步。更改目标不会删除之前同步的文件和文档。"
            : replace
              ? "保存后替换当前关联，清空选择将解除全部关联。"
              : "保留原有关联。目录及子目录会持续关联所选知识库，自动解析新增和变更的文件。"}
        </p>
      )}
      {!!selectedCount && (
        <div className="ks-chosen">
          {chosen.map((x) => (
            <button
              type="button"
              key={x.id}
              value={x.id}
              onClick={remove}
              title={"移除关联：" + x.name}
            >
              <span className="truncate">{x.name}</span>
              <X size={13} />
            </button>
          ))}
          {fileLinks.map((x) => (
            <button
              type="button"
              key={x.id}
              value={x.id}
              onClick={addTarget}
              aria-label={"设为直接同步目标：" + x.name}
              title={"设为直接同步目标：" + x.name}
            >
              <span className="truncate">{x.name}</span>
              <small>文件关联</small>
              <Plus size={13} />
            </button>
          ))}
        </div>
      )}
      <label className="form-field">
        <Search size={15} aria-hidden="true" />
        <input
          type="search"
          aria-label="搜索知识库"
          placeholder="搜索知识库"
          value={word}
          onChange={search}
        />
      </label>
      <div className="ks-options">
        {query.isLoading
          ? "正在加载…"
          : query.isError
            ? "无法加载知识库"
            : !query.data?.rows.length
              ? "没有匹配的知识库"
              : query.data.rows.map((x) => (
                  <label key={x.id}>
                    <input
                      type="checkbox"
                      value={x.id}
                      checked={linkedFiles.has(x.id) || chosen.some((y) => y.id === x.id)}
                      aria-disabled={linkedFiles.has(x.id) || undefined}
                      onChange={toggle}
                    />
                    {connection && <BookOpen size={15} />}
                    <span className="truncate" title={x.name}>
                      {x.name}
                    </span>
                    {linkedFiles.has(x.id) && <small>文件关联</small>}
                  </label>
                ))}
      </div>
      {(query.data?.total ?? 0) > 20 && (
        <Pagination page={page} setPage={setPage} total={query.data!.total} pageSize={20} />
      )}
    </>
  );
}

export function FileDialog({
  operation,
  parent,
  root,
  close,
  done,
}: {
  operation: Operation;
  parent: string;
  root: string;
  close: () => void;
  done: () => void;
}) {
  const { rows, action } = operation;
  const single = rows.length === 1 && rows[0].type !== "folder";
  const [name, setName] = useState(action === "rename" ? rows[0].name : "");
  const [path, setPath] = useState<Target[]>([{ name: "全部文件", id: root }]);
  const [chosen, setChosen] = useState<Target[]>(() =>
    single ? (rows[0].kbs_info ?? []).map((x) => ({ id: x.kb_id, name: x.kb_name })) : [],
  );
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [queue, setQueue] = useState(operation.queue ?? []);
  const [controller] = useState(() => new AbortController());
  const client = useQueryClient();
  useEffect(() => () => controller.abort(), [controller]);
  const dest = path[path.length - 1].id;
  const invalid =
    action === "upload"
      ? !queue.length
      : action === "move"
        ? rows.some((row) => row.parent_id === dest)
        : action === "link"
          ? !single && !chosen.length
          : action === "create" || action === "rename"
            ? !name.trim() || name.trim() === rows[0]?.name
            : false;
  function changeName(e: ChangeEvent<HTMLInputElement>) {
    setName(e.target.value);
  }
  function remove(e: MouseEvent<HTMLButtonElement>) {
    const value = e.currentTarget.value;
    setQueue((q) => q.filter((x) => x.path !== value));
  }
  function complete(item: PendingFile) {
    setQueue((q) => q.filter((x) => x !== item));
  }
  function append(added: PendingFile[]) {
    setQueue((q) => [...q, ...added.filter((x) => !q.some((y) => x.path === y.path))]);
  }
  async function drop(e: DragEvent) {
    e.preventDefault();
    e.stopPropagation();
    if (busy) return;
    try {
      append(await droppedFiles(e.dataTransfer));
    } catch {
      setError("无法读取文件，请重新选择");
    }
  }
  function add(e: ChangeEvent<HTMLInputElement>) {
    const added = Array.from(e.target.files ?? [], (file) => ({
      file,
      path: file.webkitRelativePath || file.name,
    }));
    append(added);
    e.target.value = "";
  }
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (busy || invalid) return;
    setBusy(true);
    setError("");
    const ids = rows.map((x) => x.id);
    const { signal } = controller;
    try {
      if (
        (action === "create" || action === "rename") &&
        (/[/\\]/.test(name) || /^(\.{1,2}|skills|\.knowledgebase)$/i.test(name.trim()))
      )
        throw Error("名称无效或已被系统保留");
      switch (action) {
        case "create":
          await createFolder(parent, name.trim(), signal);
          break;
        case "rename":
          await moveFiles(ids, "", name.trim(), signal);
          break;
        case "move":
          await moveFiles(ids, dest, "", signal);
          break;
        case "link":
          await linkFiles(
            ids,
            chosen.map((x) => x.id),
            single,
            signal,
          );
          break;
        case "delete":
          await removeFiles(ids, signal);
          break;
        case "upload":
          await uploadFiles(parent, queue, signal, complete);
          break;
      }
      if (!signal.aborted) done();
    } catch (err) {
      setError(err instanceof Error ? err.message : "操作失败，请重试");
    } finally {
      setBusy(false);
      void client.invalidateQueries({ queryKey: FileKeys.all });
      if (action === "link" || action === "delete" || action === "move") {
        void client.invalidateQueries({ queryKey: ["data-source"] });
      }
    }
  }
  return (
    <Dialog title={Labels[action]} close={close} busy={busy}>
      <form onSubmit={submit}>
        <fieldset disabled={busy}>
          {rows.length > 0 && (
            <p className="ks-summary">
              {rows.length === 1 ? rows[0].name : "已选择 " + rows.length + " 项"}
            </p>
          )}
          {(action === "create" || action === "rename") && (
            <input
              autoFocus
              aria-label="名称"
              placeholder="输入名称"
              value={name}
              maxLength={255}
              onChange={changeName}
            />
          )}
          {action === "delete" && (
            <p>确认删除所选内容？文件夹中的所有文件也将删除，此操作无法撤销。</p>
          )}
          {action === "move" && <Destination rows={rows} path={path} setPath={setPath} />}
          {action === "link" && (
            <Associations chosen={chosen} setChosen={setChosen} replace={single} />
          )}
          {action === "upload" && (
            <>
              <div className="ks-upload" onDrop={drop}>
                <Upload size={22} />
                拖放文件或文件夹到这里
                <div>
                  <label>
                    选择文件
                    <input type="file" multiple hidden onChange={add} />
                  </label>
                  <label>
                    选择文件夹
                    <input
                      type="file"
                      multiple
                      hidden
                      {...{ webkitdirectory: "" }}
                      onChange={add}
                    />
                  </label>
                </div>
              </div>
              <p>待上传 {queue.length} 个文件 · Excel 和 CSV 将作为普通文件保存</p>
              <div className="ks-options">
                {queue.map((x) => (
                  <button key={x.path} value={x.path} type="button" title="移除" onClick={remove}>
                    {x.path}
                    <X size={15} />
                  </button>
                ))}
              </div>
            </>
          )}
          {error && <p role="alert">{error}</p>}
        </fieldset>
        <footer>
          <button type="button" disabled={busy} onClick={close}>
            取消
          </button>
          <button className="ks-primary" disabled={busy || invalid}>
            {busy
              ? "处理中…"
              : "确认" + (action === "delete" ? "删除" : action === "upload" ? "上传" : "")}
          </button>
        </footer>
      </form>
    </Dialog>
  );
}
