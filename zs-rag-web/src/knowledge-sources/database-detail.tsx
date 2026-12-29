import { Remarks } from "./remarks";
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
import { ArrowLeft } from "lucide-react";
import { databasesPath } from "../library-routes";
import { DatabaseEditor } from "./database-editor";
import { Associations, Dialog } from "./dialogs";
import { connector, logs, sourceError, type SyncLog } from "./external-api";
import { LogRow, states } from "./source-card";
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

export function DatabaseCard({ entry }: { entry: SourceEntry }) {
  const { id, name, status, kb_ids } = entry;
  const viewer = useWorkspaceReadOnly() || !entry.can_manage;
  return (
    <article className="ks-connection">
      <Link className="db-card" to={linkDB(id)}>
        <div className="ks-card-title">
          <strong>{name}</strong>
          <span data-status={status}>{states[status] ?? "未启动"}</span>
        </div>
        {viewer ? (
          <small>只读结构</small>
        ) : (
          <small>
            {kb_ids?.length ? "已关联 " + kb_ids.length + " 个知识库" : "未关联知识库"}　·　每{" "}
            {entry.refresh_freq} 分钟同步
          </small>
        )}
      </Link>
      <div className="ks-card-actions">
        <Link to={linkDB(id, 1)}>查看表</Link>
        {!viewer && <Link to={linkDB(id, 2)}>同步日志</Link>}
        <Link to={linkDB(id)}>数据表 →</Link>
      </div>
    </article>
  );
}

export function DatabaseDetail({ entry }: { entry: SourceEntry }) {
  const { id, source, name, status } = entry;
  const kb_ids = entry.kb_ids ?? [];
  const kb_names = entry.kb_names ?? {};
  const path = "/" + id;
  const key = scopedStorageKey("db", id);
  const [params] = useSearchParams();
  const viewer = useWorkspaceReadOnly() || !entry.can_manage;
  const tab = (viewer ? ["1"] : ["1", "2"]).includes(params.get("tab") ?? "")
    ? Number(params.get("tab"))
    : 0;
  const navigate = useNavigate();
  const client = useQueryClient();
  const [modal, open] = useState("");
  const [diff, preview] = useState<Catalog>();
  const [busy, wait] = useState(false);
  const [error, report] = useState("");
  const [chosen, pick] = useState<{ id: string; name: string }[]>([]);
  const [word, search] = useState(() => sessionStorage.getItem(key + ":word") || "");
  const [current, setCurrent] = useState(() => sessionStorage.getItem(key) || "");
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    search(sessionStorage.getItem(key + ":word") || "");
    setCurrent(sessionStorage.getItem(key) || "");
  }, [key]);
  useEffect(() => {
    void client.invalidateQueries({ queryKey: ["db-catalog", id] });
  }, [client, id, status]);
  const schema = useQuery({
    queryKey: ["db-catalog", id],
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
  const active = (t: Table) => !!cat && !t.missing && selected(cat.scope, cat.selected, t.name);
  const count = available.filter(active).length;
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
    pick(kb_ids.map((id) => ({ id, name: kb_names[id] || id })));
  }
  function refresh() {
    void client.invalidateQueries({ queryKey: ["data-source"] });
    void client.invalidateQueries({ queryKey: ["db-catalog", id] });
    void client.invalidateQueries({ queryKey: ["source-logs", id] });
  }
  async function run(fn: () => Promise<unknown>, removed = false) {
    wait(true);
    report("");
    try {
      await fn();
      close();
      if (removed) {
        void client.invalidateQueries({ queryKey: ["data-source"] });
        navigate(databasesPath, { replace: true });
      } else refresh();
    } catch (e) {
      report(sourceError(e));
    } finally {
      wait(false);
    }
  }
  function save(next: Catalog, refresh = false, targets?: string[]) {
    return run(() => connector(path + "/catalog", "PATCH", { ...next, refresh, kb_ids: targets }));
  }
  function bind() {
    if (cat)
      void save(
        cat,
        false,
        chosen.map((x) => x.id),
      );
  }
  function apply() {
    if (diff) void save(diff, true);
  }
  function toggle() {
    void run(() => connector(path, "PATCH", { status: running ? "cancel" : "schedule" }));
  }
  function rebuild(e: MouseEvent<HTMLButtonElement>) {
    const kb_id = e.currentTarget.value;
    if (
      !kb_ids.includes(kb_id) ||
      !window.confirm(
        "全量重建将删除此连接在「" +
          (kb_names[kb_id] || kb_id) +
          "」中的历史文档和同步日志，并从头同步。确认继续？",
      )
    )
      return;
    void run(() => connector(path + "/rebuild", "POST", { kb_id }));
  }
  function retry(log: SyncLog) {
    void run(() =>
      connector(path + "/resume-failed-sync", "POST", { kb_id: log.kb_id, task_id: log.id }),
    );
  }
  function remove() {
    if (window.confirm("删除连接「" + name + "」并解除关联？"))
      void run(() => connector(path, "DELETE"), true);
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
  function change(e: MouseEvent<HTMLButtonElement>) {
    if (!cat) return;
    const { value, name } = e.currentTarget;
    const enable = value === "on";
    const rows = filtered.filter(
      (t) => !t.missing && active(t) !== enable && (!name || name === t.name),
    );
    if (
      !rows.length ||
      !window.confirm(
        (enable ? "启用" : "停用") + " " + rows.length + " 张表，保存后需手动恢复同步，是否继续？",
      )
    )
      return;
    const scope = cat.scope === "all" ? "except" : cat.scope;
    const names = new Set(cat.scope === "all" ? [] : cat.selected);
    for (const t of rows) {
      if (enable === (scope === "selected")) names.add(t.name);
      else names.delete(t.name);
    }
    void save({ ...cat, scope, selected: [...names] });
  }
  const alert = error && <p role="alert">{error}</p>;
  return (
    <div className="library-page ks db-page">
      <div className="db-line">
        <Link to={databasesPath}>
          <ArrowLeft size={16} />
          数据库
        </Link>
        <h2>{name}</h2>
        <small>
          {databaseName(source)} · {states[status] ?? "未启动"}
        </small>
        {manage && (
          <>
            <button value="config" disabled={busy} onClick={show}>
              编辑配置
            </button>
            <button value="bind" disabled={!cat || busy} onClick={show}>
              关联知识库 ({kb_ids.length})
            </button>
            <button onClick={remove} disabled={busy}>
              删除连接
            </button>
            <button
              className="ks-primary"
              disabled={busy || (!running && blocked)}
              onClick={toggle}
            >
              {running ? "停止同步" : "立即同步"}
            </button>
          </>
        )}
      </div>
      <div className="ks-top">
        <nav>
          {(viewer ? tabs.slice(0, 2) : tabs).map((label, i) => (
            <Link key={label} aria-current={tab === i ? "page" : undefined} to={linkDB(id, i)}>
              {label}
            </Link>
          ))}
        </nav>
        {manage && tab === 2 && kb_ids.length > 0 && (
          <button value="rebuild" disabled={busy || blocked || running} onClick={show}>
            全量重建
          </button>
        )}{" "}
        {manage && tab !== 2 && <Remarks database id={id} name={name} refresh={refresh} />}
        {manage && tab !== 2 && (
          <button disabled={busy} onClick={check}>
            检查结构变更
          </button>
        )}
      </div>
      {!modal && alert}
      {tab === 2 ? (
        <History id={id} busy={busy || blocked || running} retry={retry} />
      ) : schema.isError ? (
        <p role="alert">
          {sourceError(schema.error)} <button onClick={refresh}>重新加载</button>
        </p>
      ) : !cat ? (
        <p>正在读取结构…</p>
      ) : (
        <>
          <div className="db-line">
            <small>
              {cat.query
                ? "自定义 SQL 优先，选表与字段同步开关已停用"
                : available.length + " 张表 · 已启用 " + count + " 张"}
              {viewer
                ? ""
                : !kb_ids.length
                  ? "　请先关联知识库再同步"
                  : !count && !cat.query
                    ? "　没有有效表，同步已暂停"
                    : ""}
            </small>
          </div>
          {tab === 0 ? (
            <>
              <div className="db-line">
                <input
                  type="search"
                  placeholder="搜索表名、中文名或备注"
                  value={word}
                  onChange={filter}
                />
                <small>{filtered.length} 项</small>
                {selectable && (
                  <>
                    <button
                      disabled={busy || !filtered.some((t) => !t.missing && !active(t))}
                      value="on"
                      onClick={change}
                    >
                      启用筛选结果
                    </button>
                    <button disabled={busy || !filtered.some(active)} value="off" onClick={change}>
                      停用筛选结果
                    </button>
                  </>
                )}
              </div>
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
                              disabled={busy || !selectable}
                              name={t.name}
                              value={active(t) ? "off" : "on"}
                              onClick={change}
                            >
                              {active(t) ? "已启用" : "已停用"}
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
            </>
          ) : (
            <div className="db-split">
              <aside>
                <input type="search" placeholder="搜索表名或备注" value={word} onChange={filter} />
                <div>
                  {filtered.map((t) => (
                    <button
                      key={t.name}
                      onClick={select}
                      value={t.name}
                      aria-current={t === table ? "true" : undefined}
                    >
                      {t.name} {t.missing ? "失效" : t.label}
                    </button>
                  ))}
                </div>
                <button value="relations" onClick={show}>
                  表关系 ({cat.relations.length})
                </button>
                <button value="er" onClick={show}>
                  ER 图
                </button>
              </aside>
              {table ? (
                <Structure
                  key={table.name + ":" + cat.version}
                  table={table}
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
      {modal === "config" && (
        <DatabaseEditor entry={entry} source={source} close={close} saved={refresh} />
      )}
      {modal === "rebuild" && manage && (
        <Dialog title="选择要重建的知识库" close={close} busy={busy}>
          <p>仅重建所选知识库，删除该连接在此库中的旧文档和日志后重新同步。</p>
          {kb_ids.map((id) => (
            <button key={id} value={id} disabled={busy || blocked || running} onClick={rebuild}>
              {kb_names[id] || id}
            </button>
          ))}
          {alert}
        </Dialog>
      )}{" "}
      {modal === "bind" && (
        <Dialog title="关联知识库" close={close} busy={busy}>
          <Associations chosen={chosen} setChosen={pick} replace />
          <p>保存后暂停调度，清空关联后无法启动同步。</p>
          {alert}
          <footer>
            <button className="ks-primary" disabled={busy} onClick={bind}>
              保存关联
            </button>
          </footer>
        </Dialog>
      )}
      {modal === "check" && diff && (
        <Dialog title="结构变更" close={close} busy={busy}>
          {diff.changes?.length ? (
            <>
              <p>应用后暂停调度。新增表确认后按当前选表范围生效；已有表的新增字段默认关闭并隐藏，失效对象的备注和历史文档保留。</p>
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

function History({
  id,
  busy,
  retry,
}: {
  id: string;
  busy: boolean;
  retry: (log: SyncLog) => void;
}) {
  const [page, go] = useState(1);
  const [status, set] = useState("");
  const q = useQuery({
    queryKey: ["source-logs", id, page, status],
    queryFn: ({ signal }) => logs(id, page, status, signal),
    refetchInterval: 5000,
  });
  function filter(e: ChangeEvent<HTMLSelectElement>) {
    set(e.target.value);
    go(1);
  }
  function flip(e: MouseEvent<HTMLButtonElement>) {
    go(Number(e.currentTarget.value));
  }
  return (
    <div className="db-history">
      <div className="db-line">
        <select onChange={filter} value={status}>
          <option value="">全部状态</option>
          {Object.entries(states).map(([k, v]) => (
            <option key={k} value={k}>
              {v}
            </option>
          ))}
        </select>
        <button disabled={page === 1} onClick={flip} value={page - 1}>
          上一页
        </button>
        {page}
        <button disabled={page * 10 >= (q.data?.total ?? 0)} value={page + 1} onClick={flip}>
          下一页
        </button>
      </div>
      {q.isError ? (
        sourceError(q.error)
      ) : !q.data ? (
        "正在加载…"
      ) : q.data.logs?.length ? (
        q.data.logs.map((log) => <LogRow key={log.id} log={log} busy={busy} retry={retry} />)
      ) : (
        <p className="ks-empty">暂无同步日志</p>
      )}
    </div>
  );
}
