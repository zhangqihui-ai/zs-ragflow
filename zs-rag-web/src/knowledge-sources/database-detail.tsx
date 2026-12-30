import { useWorkspaceReadOnly } from "../../../web/src/hooks/use-workspace-read-only";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  useState,
  useEffect,
  useLayoutEffect,
  useRef,
  type ChangeEvent,
  type MouseEvent,
} from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { History as HistoryIcon, Network, RefreshCw, Search, Table2, Workflow } from "lucide-react";
import { DetailNavigation } from "./detail-navigation";
import { databasesPath } from "../library-routes";
import { Dialog } from "./dialogs";
import { connector, sourceError } from "./external-api";
import { states, SyncLogKeys } from "./sync-history";
import { SyncLogDialog } from "./sync-log-dialog";
import {
  databaseName,
  linkDB,
  matches,
  selected,
  tabs,
  type Catalog,
  type Table,
} from "./database-model";
import { Relations } from "./relations";
import { scopedStorageKey } from "./storage-scope";
import { Structure } from "./structure";

export function DatabaseDetail({ entry }: { entry: SourceEntry }) {
  const { id, source, name, status } = entry;
  const kb_ids = entry.kb_ids ?? [];
  const path = "/" + id;
  const key = scopedStorageKey("db", id);
  const [params] = useSearchParams();
  const viewer = useWorkspaceReadOnly() || !entry.can_manage;
  const tab = params.get("tab") === "1" ? 1 : 0;
  const navigate = useNavigate();
  const client = useQueryClient();
  const [modal, open] = useState("");
  const [diff, preview] = useState<Catalog>();
  const [busy, wait] = useState(false);
  const [pendingSelection, setPendingSelection] = useState<Pick<Catalog, "scope" | "selected">>();
  const [error, report] = useState("");
  const [word, search] = useState(() => sessionStorage.getItem(key + ":word") || "");
  const [current, setCurrent] = useState(() => sessionStorage.getItem(key) || "");
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    search(sessionStorage.getItem(key + ":word") || "");
    setCurrent(sessionStorage.getItem(key) || "");
  }, [key]);
  useEffect(() => {
    void client.invalidateQueries({ queryKey: SyncLogKeys.catalog(id) }, { cancelRefetch: false });
  }, [client, id, status]);
  const schema = useQuery({
    queryKey: SyncLogKeys.catalog(id),
    queryFn: ({ signal }) => connector<Catalog>(path + "/catalog", "GET", undefined, signal),
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
  const cat = schema.data;
  const manage = !viewer && !cat?.read_only;
  const available = cat?.tables.filter((t) => !t.missing) ?? [];
  const table = cat?.tables.find((t) => t.name === current) ?? available[0] ?? cat?.tables[0];
  const filtered = cat?.tables.filter((t) => matches(t, word)) ?? [];
  const selection = pendingSelection ?? cat;
  const active = (t: Table) =>
    !!selection && !t.missing && selected(selection.scope, selection.selected, t.name);
  const count = available.filter(active).length;
  const searching = !!word.trim();
  const hint =
    !viewer && !kb_ids.length
      ? "请返回数据库卡片，点击「知识库」旁的链接图标完成关联"
      : !viewer && !count && !cat?.query
        ? "没有启用的数据表，同步已暂停"
        : "";
  const running = status === "1" || status === "5";
  const blocked = !manage || !kb_ids.length || !cat || (!cat.query && !count);
  const selectable = manage && source === "mysql" && !cat?.query;
  useLayoutEffect(() => {
    if (list.current) list.current.scrollTop = Number(sessionStorage.getItem(key + ":top"));
  }, [key, tab, !!cat]);
  function scroll() {
    sessionStorage.setItem(key + ":top", String(list.current?.scrollTop ?? 0));
  }
  function filter(e: ChangeEvent<HTMLInputElement>) {
    search(e.target.value);
    sessionStorage.setItem(key + ":word", e.target.value);
    sessionStorage.removeItem(key + ":top");
    list.current?.scrollTo(0, 0);
  }
  function select(e: MouseEvent<HTMLButtonElement>) {
    const n = e.currentTarget.value;
    setCurrent(n);
    sessionStorage.setItem(key, n);
    if (tab !== 1) navigate(linkDB(id, 1));
  }
  function close() {
    open("");
    preview(undefined);
    report("");
  }
  function show(e: MouseEvent<HTMLButtonElement>) {
    report("");
    open(e.currentTarget.value);
  }
  async function refresh() {
    // Finish reading the committed version and signature before unlocking the next edit.
    await schema.refetch({ cancelRefetch: true });
    void client.invalidateQueries({ queryKey: ["data-source"] });
    void client.invalidateQueries({ queryKey: SyncLogKeys.source(id) });
  }
  async function run(fn: () => Promise<unknown>) {
    wait(true);
    report("");
    try {
      await fn();
      close();
      await refresh();
      return true;
    } catch (e) {
      report(sourceError(e));
      return false;
    } finally {
      wait(false);
    }
  }
  function save(next: Catalog, refresh = false) {
    return run(() => connector(path + "/catalog", "PATCH", { ...next, refresh }));
  }
  function apply() {
    if (diff) void save(diff, true);
  }
  function toggle() {
    void run(() => connector(path, "PATCH", { status: running ? "cancel" : "schedule" }));
  }
  async function check() {
    wait(true);
    report("");
    try {
      preview(await connector<Catalog>(path + "/catalog?refresh=1"));
      open("check");
    } catch (e) {
      report(sourceError(e));
    } finally {
      wait(false);
    }
  }
  async function change(e: MouseEvent<HTMLButtonElement>) {
    if (!cat || busy || !selectable) return;
    const { value, name } = e.currentTarget;
    const enable = value === "on";
    const row = cat.tables.find((t) => t.name === name);
    if (!row || row.missing || active(row) === enable) return;
    const scope = cat.scope === "all" ? "except" : cat.scope;
    const names = new Set(cat.scope === "all" ? [] : cat.selected);
    if (enable === (scope === "selected")) names.add(name);
    else names.delete(name);
    const next: Pick<Catalog, "scope" | "selected"> = { scope, selected: [...names] };
    setPendingSelection(next);
    try {
      await save({ ...cat, ...next });
    } finally {
      setPendingSelection(undefined);
    }
  }
  const alert = error && <p role="alert">{error}</p>;
  return (
    <div className="library-page ks db-page db-detail">
      <div className="db-line">
        <DetailNavigation
          to={databasesPath}
          label="数据库"
          name={name}
          badge={databaseName(source) + " · " + (states[status] ?? "未启动")}
        />
        {manage && (
          <div className="db-line">
            <button
              className="ks-primary"
              disabled={busy || (!running && blocked)}
              onClick={toggle}
            >
              {running ? "停止同步" : "立即同步"}
            </button>
            <button disabled={busy} onClick={check}>
              <RefreshCw size={14} /> 检查结构变更
            </button>
          </div>
        )}
      </div>
      <div className="ks-top">
        <nav>
          {tabs.map((label, i) => (
            <Link key={label} aria-current={tab === i ? "page" : undefined} to={linkDB(id, i)}>
              {label}
            </Link>
          ))}
        </nav>
        {!viewer && (
          <div className="db-utilities">
            <button value="logs" onClick={show}>
              <HistoryIcon size={14} />
              同步日志
            </button>
          </div>
        )}
      </div>
      {!modal && alert}
      {schema.isError ? (
        <p role="alert">
          {sourceError(schema.error)} <button onClick={refresh}>重新加载</button>
        </p>
      ) : !cat ? (
        <p>正在读取结构…</p>
      ) : (
        <>
          {(tab === 0 || cat.query || hint) && (
            <div className="db-line db-table-tools">
              {tab === 0 && (
                <>
                  <label className="form-field">
                    <Search size={15} aria-hidden="true" />
                    <input
                      type="search"
                      aria-label="搜索表名、中文名或备注"
                      placeholder="搜索表名、中文名或备注"
                      value={word}
                      onChange={filter}
                    />
                  </label>
                  <small role="status">
                    {searching ? "匹配" : "共"} {filtered.length} 张表
                    {!cat.query &&
                      (searching
                        ? " · 其中已启用 " + filtered.filter(active).length + " 张"
                        : " · 已启用 " + count + " 张")}
                  </small>
                </>
              )}
              {cat.query && <small>自定义 SQL 优先，选表与字段同步开关已停用</small>}
              {hint && <small>{hint}</small>}
            </div>
          )}
          {tab === 0 ? (
            <div className="ks-scroll" ref={list} onScroll={scroll}>
              <table>
                <thead>
                  <tr>
                    {["表名", "中文名", "备注", "字段数", "行数", "同步", "最近成功"].map((s) => (
                      <th key={s}>{s}</th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {filtered.map((t) => (
                    <tr key={t.name}>
                      <td>
                        <button value={t.name} onClick={select}>
                          {t.name}
                        </button>
                      </td>
                      <td>{t.label || "—"}</td>
                      <td>{t.note || t.comment || "—"}</td>
                      <td>{t.fields.filter((f) => !f.missing).length}</td>
                      <td>{t.rows == null ? "未知" : "约 " + t.rows}</td>
                      <td>
                        {t.missing ? (
                          "已失效"
                        ) : cat.query ? (
                          "SQL"
                        ) : (
                          <button
                            className="db-sync-state"
                            role="switch"
                            aria-checked={active(t)}
                            aria-label={t.name + " 同步"}
                            title={active(t) ? "停用同步" : "启用同步"}
                            disabled={busy || !selectable}
                            name={t.name}
                            value={active(t) ? "off" : "on"}
                            onClick={change}
                          >
                            <span className="db-switch" />
                          </button>
                        )}
                      </td>
                      <td>{cat.last[t.name] || "—"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {!filtered.length && <p className="ks-empty">没有匹配的数据表</p>}
            </div>
          ) : (
            <div className="db-split db-browser">
              <aside>
                <header>
                  <strong>数据表</strong>
                  <small>
                    {cat.query
                      ? available.length + " 张"
                      : "已启用 " + count + " / " + available.length}
                  </small>
                </header>
                <label className="form-field">
                  <Search size={14} />
                  <input
                    type="search"
                    aria-label="搜索表名或备注"
                    placeholder="搜索表名或备注"
                    value={word}
                    onChange={filter}
                  />
                </label>
                <div className="db-table-list">
                  {filtered.map((t) => (
                    <button
                      key={t.name}
                      onClick={select}
                      value={t.name}
                      aria-current={t === table ? "true" : undefined}
                    >
                      <Table2 size={14} />
                      <span className="truncate" title={t.name + " " + t.label}>
                        {t.name} {t.label}
                      </span>
                      {t.missing && <small>失效</small>}
                    </button>
                  ))}
                  {!filtered.length && <p className="ks-empty">没有匹配的数据表</p>}
                </div>
                <footer>
                  <button value="relations" onClick={show}>
                    <Network size={14} /> 表关系 ({cat.relations.length})
                  </button>
                  <button value="er" onClick={show}>
                    <Workflow size={14} /> ER 图
                  </button>
                </footer>
              </aside>
              {table ? (
                <Structure
                  key={table.name}
                  table={table}
                  active={active(table)}
                  selectable={selectable}
                  toggle={change}
                  cat={cat}
                  id={id}
                  edit={manage}
                  save={save}
                  busy={busy}
                />
              ) : (
                <p>暂无数据表</p>
              )}
            </div>
          )}
        </>
      )}
      {modal === "logs" && !viewer && <SyncLogDialog entry={entry} close={close} />}
      {modal === "check" && diff && (
        <Dialog title="结构变更" close={close} busy={busy}>
          {diff.changes?.length ? (
            <>
              <p>
                应用后暂停调度。新增表确认后按当前选表范围生效；已有表的新增字段默认关闭并隐藏，失效对象的备注和历史文档保留。
              </p>
              {diff.changes.map((s, i) => (
                <div key={i}>{s}</div>
              ))}
              {alert}
              <footer>
                <button onClick={close}>取消</button>
                <button disabled={busy} className="ks-primary" onClick={apply}>
                  确认应用
                </button>
              </footer>
            </>
          ) : (
            <p>未发现结构变更</p>
          )}
        </Dialog>
      )}
      {(modal === "er" || modal === "relations") && cat && (
        <Relations
          cat={cat}
          current={table?.name}
          edit={manage}
          diagram={modal === "er"}
          close={close}
          save={save}
          busy={busy}
          error={error}
        />
      )}
    </div>
  );
}
