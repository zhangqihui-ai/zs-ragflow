import { BookList, Workbook, ImportBook, useBooks } from "./workbooks";
import { DatabaseDetail } from "./database-detail";
import { SyncLogDialog } from "./sync-log-dialog";
import { engines, linkDB } from "./database-model";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useListDataSource } from "@/pages/user-setting/data-source/hooks";
import {
  ChevronRight,
  Cloud,
  Database,
  Files,
  FolderOpen,
  FolderPlus,
  Plus,
  Search,
  Sheet,
  Upload,
} from "lucide-react";
import {
  Fragment,
  lazy,
  useEffect,
  useRef,
  useState,
  type ChangeEvent,
  type DragEvent,
} from "react";
import { Link, Navigate, useLocation, useSearchParams } from "react-router";
import { useWorkspaceReadOnly } from "../../../web/src/hooks/use-workspace-read-only";
import {
  databasesPath,
  externalPath,
  filesPath,
  sourceRedirect,
  tablesPath,
} from "../library-routes";
import { dataSourceDetail } from "../settings/routes";
import {
  AddConnection,
  Connections,
  CustomSources,
  Databases,
  isExternalSource,
} from "./connections";
import { FileDialog, type Operation } from "./dialogs";
import { FileList } from "./file-list";
import { ancestors, droppedFiles, FileKeys, listFiles, protectedEntry } from "./files-api";
import "./sources.css";
import "./database.css";
const DataSourceDetail = lazy(
  () => import("@/pages/user-setting/data-source/data-source-detail-page"),
);

function FileMenu({ open }: { open: (op: Operation) => void }) {
  const menu = useRef<HTMLDetailsElement>(null);
  const directory = useRef<HTMLInputElement>(null);
  const local = useRef<HTMLInputElement>(null);
  function hide() {
    menu.current!.open = false;
  }
  function upload() {
    hide();
    local.current?.click();
  }
  function uploadFolder() {
    hide();
    directory.current?.click();
  }
  function create() {
    hide();
    open({ action: "create", rows: [] });
  }
  function picked(e: ChangeEvent<HTMLInputElement>) {
    const queue = Array.from(e.target.files ?? [], (file) => ({
      file,
      path: file.webkitRelativePath || file.name,
    }));
    if (queue.length) open({ action: "upload", rows: [], queue });
    e.target.value = "";
  }
  useEffect(() => {
    function outside(e: Event) {
      if (!menu.current?.contains(e.target as Node)) hide();
    }
    function escape(e: KeyboardEvent) {
      if (e.key === "Escape") hide();
    }
    document.addEventListener("pointerdown", outside);
    document.addEventListener("keydown", escape);
    return () => {
      document.removeEventListener("pointerdown", outside);
      document.removeEventListener("keydown", escape);
    };
  }, []);
  return (
    <details ref={menu} className="ks-menu">
      <summary className="ks-primary">
        <Plus size={16} />
        添加文件
      </summary>
      <div>
        <button onClick={upload}>
          <Upload size={16} />
          上传文件
        </button>
        <button onClick={uploadFolder}>
          <FolderOpen size={16} />
          上传文件夹
        </button>
        <button onClick={create}>
          <FolderPlus size={16} />
          新建文件夹
        </button>
      </div>
      <input type="file" ref={local} multiple hidden onChange={picked} />
      <input
        type="file"
        ref={directory}
        multiple
        hidden
        {...{ webkitdirectory: "" }}
        onChange={picked}
      />
    </details>
  );
}

export default function KnowledgeSources() {
  const { pathname, search } = useLocation();
  const lastFiles = useRef(filesPath);
  const scroll = useRef({ query: "", top: 0 });
  useEffect(() => {
    if (pathname === filesPath) lastFiles.current = filesPath + search;
  }, [pathname, search]);
  const redirect = sourceRedirect(pathname);
  if (redirect) return <Navigate replace to={redirect + search} />;
  return (
    <SourcePage
      key={pathname}
      path={pathname}
      fileHref={lastFiles.current}
      scroll={scroll.current}
    />
  );
}

function SourcePage({
  path,
  fileHref,
  scroll,
}: {
  path: string;
  fileHref: string;
  scroll: { query: string; top: number };
}) {
  const viewer = useWorkspaceReadOnly();
  const books = useBooks();
  const [params, setParams] = useSearchParams();
  const isFiles = path === filesPath;
  const database = path === databasesPath;
  const external = path === externalPath;
  const client = useQueryClient();
  useEffect(() => {
    if ((!external && !database) || viewer) return;
    const timer = setInterval(() => {
      if (!document.hidden) void client.invalidateQueries({ queryKey: ["data-source"] });
    }, 10000);
    return () => clearInterval(timer);
  }, [client, external, database, viewer]);
  const { list, categorizedList, isFetching } = useListDataSource(undefined, !viewer || database);
  const [op, setOp] = useState<Operation>();
  const [message, report] = useState("");
  const [revision, refresh] = useState(0);
  const folder = params.get("folderId") ?? params.get("parent_id") ?? "";
  const word = params.get("keywords") ?? "";
  const page = Math.max(1, Number.parseInt(params.get("page") || "1") || 1);
  const size = Number(params.get("page_size"));
  const pageSize = [10, 20, 50, 100].includes(size) ? size : 20;
  const request = new URLSearchParams({
    parent_id: folder,
    page: String(page),
    page_size: String(pageSize),
    keywords: word,
    orderby: params.get("orderby") || "create_time",
    desc: params.get("desc") || "true",
  });
  const query = request.toString();
  const files = useQuery({
    queryKey: FileKeys.page(query),
    queryFn: ({ signal }) => listFiles(query, signal),
    enabled: isFiles,
    retry: false,
  });
  const rootQuery = "parent_id=&page=1&page_size=20&keywords=&orderby=create_time&desc=true";
  const root = useQuery({
    queryKey: FileKeys.page(rootQuery),
    queryFn: ({ signal }) => listFiles(rootQuery, signal),
    enabled: query !== rootQuery || !isFiles,
    staleTime: 30000,
    retry: false,
  });
  const crumbs = useQuery({
    queryKey: FileKeys.path(folder),
    queryFn: ({ signal }) => ancestors(folder, signal),
    enabled: isFiles && !!folder,
    staleTime: 30000,
    retry: false,
  });
  const data = files.data;
  const writable =
    isFiles &&
    !viewer &&
    !!data &&
    !protectedEntry(data.parent_folder) &&
    (!folder || (!!crumbs.data && !crumbs.data.some(protectedEntry)));
  useEffect(() => {
    close();
    report("");
  }, [folder]);
  useEffect(() => {
    if (!message) return;
    const timeout = setTimeout(dismiss, 4000);
    return () => clearTimeout(timeout);
  }, [message]);
  const [input, setInput] = useState(word);
  // Pagination can change the size and reset the page in the same event.
  const latestParams = useRef(params);
  latestParams.current = params;
  function update(values: Record<string, string>) {
    const next = new URLSearchParams(latestParams.current);
    for (const [key, value] of Object.entries(values)) {
      if (value) next.set(key, value);
      else next.delete(key);
    }
    latestParams.current = next;
    setParams(next, { replace: true });
  }
  useEffect(() => {
    setInput(word);
  }, [word, folder]);
  useEffect(() => {
    if (input === word) return;
    const timeout = setTimeout(() => update({ keywords: input, page: "1" }), 300);
    return () => clearTimeout(timeout);
  }, [input, word, folder, params]);
  useEffect(() => {
    if (!isFiles || !data) return;
    const last = Math.max(1, Math.ceil(data.total / pageSize));
    if (page > last) update({ page: String(last) });
  }, [data, page, pageSize, isFiles]);
  function change(e: ChangeEvent<HTMLInputElement>) {
    setInput(e.target.value);
  }
  function close() {
    setOp(undefined);
  }
  function done() {
    close();
    refresh((x) => x + 1);
    report("操作成功");
  }
  function drag(e: DragEvent) {
    if (e.dataTransfer.types.includes("Files")) e.preventDefault();
  }
  async function drop(e: DragEvent) {
    e.preventDefault();
    if (!writable || op) return;
    try {
      const queue = await droppedFiles(e.dataTransfer);
      if (queue.length) setOp({ action: "upload", rows: [], queue });
    } catch {
      report("无法读取拖放的文件，请重新选择");
    }
  }
  if (path === dataSourceDetail || path.endsWith("/detail")) {
    const source = list?.find((x) => x.id === params.get("id"))?.source;
    if (!source && isFetching) return <p className="ks-empty">正在定位连接…</p>;
    if (source && engines.includes(source))
      return <Navigate replace to={linkDB(params.get("id")!)} />;
    if (path.endsWith("/detail") && source)
      return (
        <div className="settings-scroll-content">
          <DataSourceDetail />
        </div>
      );
    const base = source && Databases.includes(source) ? databasesPath : externalPath;
    return <Navigate replace to={source ? base + "/detail?" + params : base} />;
  }
  const logRequested = !!params.get("id") && (external || (database && params.get("tab") === "2"));
  const logEntry =
    logRequested &&
    !viewer &&
    list?.find(
      (x) =>
        x.id === params.get("id") &&
        (database
          ? engines.includes(x.source) && x.can_manage
          : isExternalSource(x.source) && x.can_manage !== false),
    );
  function closeLogs() {
    setParams({}, { replace: true });
  }
  if (database && params.get("id") && !logRequested) {
    const entry = list?.find((x) => x.id === params.get("id") && engines.includes(x.source));
    return entry ? (
      <DatabaseDetail key={entry.id} entry={entry} />
    ) : (
      <p className="ks-empty">
        {isFetching ? "正在加载…" : "连接不存在或无权访问"}{" "}
        <Link to={databasesPath}>返回数据库</Link>
      </p>
    );
  }
  if (path === tablesPath && params.get("id"))
    return <Workbook key={params.get("id")} id={params.get("id")!} viewer={viewer} />;
  const count = list?.filter((x) => Databases.includes(x.source)).length;
  const tabs = [
    { name: "文件", to: filesPath, icon: Files, count: root.data?.total },
    { name: "表格", to: tablesPath, icon: Sheet, count: books.data?.length },
    { name: "数据库", to: databasesPath, icon: Database, count },
  ];
  const mergedGroups = [...categorizedList];
  if (list?.length) {
    for (const [sourceId, info] of Object.entries(CustomSources)) {
      if (mergedGroups.some((g) => g.id === sourceId)) continue;
      const items = list.filter((entry) => entry.source === sourceId);
      if (items.length) mergedGroups.push({ id: sourceId, ...info, list: items });
    }
  }
  return (
    <div className="library-page ks" onDragOver={drag} onDrop={drop}>
      <div className="ks-top">
        <nav>
          {tabs.map(({ name, to, icon: Icon, count }) => (
            <Link
              key={to}
              to={to === filesPath ? (isFiles ? filesPath + "?" + params : fileHref) : to}
              aria-current={path === to || (external && to === filesPath) ? "page" : undefined}
            >
              <Icon size={16} />
              {name}
              {count !== undefined && <small>{count}</small>}
            </Link>
          ))}
        </nav>
        {writable && <FileMenu open={setOp} />}
        {!viewer && path === tablesPath && <ImportBook />}
        {!viewer && (database || external) && <AddConnection database={database} />}
      </div>
      {(isFiles || external) && (
        <div className="ks-tools">
          <nav>
            <Link to={isFiles ? filesPath : fileHref} aria-current={isFiles ? "page" : undefined}>
              <FolderOpen size={15} />
              全部文件
            </Link>
            {!viewer && (
              <Link to={externalPath} aria-current={external ? "page" : undefined}>
                <Cloud size={15} />
                外部文档源 {list && <small>{list.length - (count ?? 0)}</small>}
              </Link>
            )}
          </nav>
          {isFiles && (
            <label className="form-field ks-search">
              <Search size={15} />
              <input type="search" placeholder="搜索文件或文件夹" value={input} onChange={change} />
            </label>
          )}
        </div>
      )}
      {isFiles && crumbs.data && crumbs.data.length > 1 && (
        <div className="ks-crumb ks-path-bar" role="navigation" aria-label="目录路径">
          <Link className="ks-crumb-root" to={filesPath} title="返回全部文件根目录">
            <FolderOpen size={16} />
            <span>root</span>
          </Link>
          {crumbs.data.slice(1).map((x, idx, arr) => {
            const isLast = idx === arr.length - 1;
            return (
              <Fragment key={x.id}>
                <ChevronRight size={14} className="ks-crumb-sep" />
                {isLast ? (
                  <span className="ks-crumb-current" title={x.name} aria-current="page">
                    {x.name}
                  </span>
                ) : (
                  <Link title={x.name} to={filesPath + "?folderId=" + encodeURIComponent(x.id)}>
                    <span>{x.name}</span>
                  </Link>
                )}
              </Fragment>
            );
          })}
        </div>
      )}
      {message && (
        <button className="ks-status" role="status" onClick={dismiss}>
          {message} ×
        </button>
      )}
      {isFiles &&
        (files.isError || crumbs.isError ? (
          <p className="ks-empty">
            目录不存在或无权访问。<Link to={filesPath}>返回全部文件</Link>
          </p>
        ) : data ? (
          <FileList
            key={query + ":" + revision}
            data={data}
            scroll={scroll}
            readOnly={!writable}
            open={setOp}
            params={request}
            update={update}
            report={report}
          />
        ) : (
          <p className="ks-empty">正在加载文件…</p>
        ))}
      {op && writable && (
        <FileDialog
          key={folder}
          operation={op}
          parent={folder || data.parent_folder.id}
          root={crumbs.data?.[0]?.id ?? data.parent_folder.id}
          close={close}
          done={done}
        />
      )}
      {(external || database) &&
        (!list ? (
          <p className="ks-empty">{isFetching ? "正在加载连接…" : "连接列表加载失败"}</p>
        ) : (
          <Connections
            groups={mergedGroups.filter((x) =>
              viewer ? engines.includes(x.id) : Databases.includes(x.id) === database,
            )}
          />
        ))}
      {logEntry ? (
        <SyncLogDialog key={logEntry.id} entry={logEntry} close={closeLogs} />
      ) : (
        logRequested &&
        !isFetching && (
          <button className="ks-status" onClick={closeLogs}>
            连接不存在或无权访问 ×
          </button>
        )
      )}
      {path === tablesPath && <BookList query={books} />}
    </div>
  );
  function dismiss() {
    report("");
  }
}
