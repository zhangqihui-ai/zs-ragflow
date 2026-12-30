import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  useRef,
  useState,
  type ChangeEvent,
  type MouseEvent,
  type FormEvent,
  type ReactNode,
} from "react";
import { ApiError } from "../session";
import { SyncLogKeys } from "./sync-history";
import { ChevronLeft, ChevronRight, Pencil, Search } from "lucide-react";
import { connector, sourceError } from "./external-api";
import type { Table, Catalog, Field } from "./database-model";

const modes = { show: "显示", mask: "脱敏", hide: "隐藏" };
type Draft = {
  label?: string;
  note?: string;
  fields: Map<string, Partial<Pick<Field, "label" | "note" | "preview">>>;
};
export function Structure({
  id,
  cat,
  table,
  active,
  selectable,
  toggle,
  edit,
  save,
  busy,
}: {
  id: string;
  cat: Catalog;
  table: Table;
  active: boolean;
  selectable: boolean;
  toggle: (event: MouseEvent<HTMLButtonElement>) => void;
  edit: boolean;
  save: (cat: Catalog) => Promise<boolean>;
  busy: boolean;
}) {
  const [draft, set] = useState<Draft>();
  const [pending, setPending] = useState<{ name: string; enabled: boolean }>();
  const [data, preview] = useState(false);
  const [word, search] = useState("");
  const t = draft
    ? {
        ...table,
        ...draft,
        fields: table.fields.map((field) => ({ ...field, ...draft.fields.get(field.name) })),
      }
    : table;
  const query = word.trim().toLowerCase();
  const fields = query
    ? t.fields.filter((field) =>
        [field.name, field.type, field.label, field.comment, field.note].some((v) =>
          v?.toLowerCase().includes(query),
        ),
      )
    : t.fields;
  function filter(e: ChangeEvent<HTMLInputElement>) {
    search(e.target.value);
  }
  function change(e: ChangeEvent<HTMLInputElement | HTMLSelectElement>) {
    if (!draft) return;
    const { name, value, dataset } = e.currentTarget;
    if (dataset.index === undefined) set({ ...draft, [name]: value });
    else {
      const key = t.fields[Number(dataset.index)].name;
      const fields = new Map(draft.fields);
      fields.set(key, { ...fields.get(key), [name]: value });
      set({ ...draft, fields });
    }
  }
  function start() {
    search("");
    set({ fields: new Map() });
  }
  function cancel() {
    set(undefined);
  }
  function saveTable(next: Table) {
    return save({ ...cat, tables: cat.tables.map((x) => (x === table ? next : x)) });
  }
  async function apply() {
    if (await saveTable(t)) cancel();
  }
  async function toggleField(e: MouseEvent<HTMLButtonElement>) {
    if (!active || busy || pending || !edit || cat.query) return;
    const field = table.fields.find((item) => item.name === e.currentTarget.value);
    if (!field || field.missing) return;
    const enabled = !field.enabled;
    setPending({ name: field.name, enabled });
    try {
      await saveTable({
        ...table,
        fields: table.fields.map((item) => (item === field ? { ...item, enabled } : item)),
      });
    } finally {
      setPending(undefined);
    }
  }
  function view(e: MouseEvent<HTMLButtonElement>) {
    preview(e.currentTarget.value === "data");
  }
  function input(item: Table | Field, name: "label" | "note", i?: number) {
    return draft ? (
      <input
        disabled={busy}
        aria-label={item.name + (name === "label" ? "中文名" : "备注")}
        name={name}
        value={item[name]}
        data-index={i}
        onChange={change}
      />
    ) : (
      item[name] || "—"
    );
  }
  const views = (
    <div className="db-views" role="group" aria-label="查看方式">
      <button value="structure" aria-pressed={!data} onClick={view}>
        表结构
      </button>
      {edit && !t.missing && (
        <button disabled={!!draft} value="data" aria-pressed={data} onClick={view}>
          数据预览
        </button>
      )}
    </div>
  );
  return (
    <section className="db-structure">
      <header className="db-table-heading">
        <strong className="truncate" title={t.name}>
          {t.name}
        </strong>
        {t.missing ? (
          <small>已失效</small>
        ) : cat.query ? (
          <small>自定义 SQL</small>
        ) : selectable ? (
          <button
            className="db-table-toggle"
            role="switch"
            aria-checked={active}
            aria-label={t.name + " 同步"}
            disabled={busy || !!draft}
            name={t.name}
            value={active ? "off" : "on"}
            onClick={toggle}
          >
            <span className="db-switch" />
            {active ? "已启用" : "已停用"}
          </button>
        ) : (
          <small>{active ? "已启用" : "已停用"}</small>
        )}
        {!draft && edit && !data && !t.missing && (
          <button onClick={start} disabled={busy} title="编辑中文名、备注和预览方式">
            <Pencil size={14} /> 编辑
          </button>
        )}
        {draft && (
          <>
            <button disabled={busy} onClick={cancel}>
              取消
            </button>
            <button disabled={busy} className="ks-primary" onClick={apply}>
              保存设置
            </button>
          </>
        )}
      </header>
      {draft ? (
        <div className="db-line">
          中文名 {input(t, "label")} 表备注 {input(t, "note")}
          {t.comment && <small>原始注释：{t.comment}</small>}
        </div>
      ) : (
        <small className="db-table-description">
          {[t.label, t.note, t.comment].filter(Boolean).join(" · ") || "暂无备注"}
        </small>
      )}
      {data && edit ? (
        <Rows id={id} table={t.name} version={cat.version} busy={busy}>
          {views}
        </Rows>
      ) : (
        <>
          <div className="db-view-tools">
            {views}
            {edit && active && !cat.query && !draft && <small>更改同步字段后需手动恢复同步</small>}
            {draft ? (
              <small>脱敏和隐藏仅影响预览，实际同步由字段开关控制。</small>
            ) : (
              <label className="form-field">
                <Search size={14} />
                <input
                  type="search"
                  placeholder="搜索字段、类型或备注"
                  aria-label="搜索字段、类型或备注"
                  value={word}
                  onChange={filter}
                />
              </label>
            )}
          </div>

          <div className="ks-scroll">
            <table className="db-fields">
              <thead>
                <tr>
                  {["字段名", "类型", "原始注释", "中文名", "业务备注", "同步", "预览"].map((v) => (
                    <th key={v}>{v}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {fields.map((f, i) => (
                  <tr key={f.name}>
                    <td>
                      {f.name}{" "}
                      {f.pk && (
                        <span className="db-key" title="主键">
                          PK
                        </span>
                      )}{" "}
                      {f.missing && "失效"}
                    </td>
                    <td>
                      {f.type} <small>{f.nullable ? "可空" : "非空"}</small>
                    </td>
                    <td>{f.comment || "—"}</td>
                    <td>{input(f, "label", i)}</td>
                    <td>{input(f, "note", i)}</td>
                    <td>
                      {cat.query ? (
                        "SQL"
                      ) : (
                        <button
                          type="button"
                          className="db-sync-state"
                          role="switch"
                          aria-checked={
                            active &&
                            !f.missing &&
                            (pending?.name === f.name ? pending.enabled : f.enabled)
                          }
                          aria-label={f.name + " 同步"}
                          value={f.name}
                          title={!active ? "请先启用数据表同步" : undefined}
                          disabled={!active || !edit || busy || !!pending || f.missing}
                          onClick={toggleField}
                        >
                          <span className="db-switch" />
                        </button>
                      )}
                    </td>
                    <td>
                      {draft ? (
                        <select
                          name="preview"
                          aria-label={f.name + " 预览"}
                          data-index={i}
                          value={f.preview}
                          disabled={busy || f.missing}
                          onChange={change}
                        >
                          {Object.entries(modes).map(([k, v]) => (
                            <option key={k} value={k}>
                              {v}
                            </option>
                          ))}
                        </select>
                      ) : (
                        modes[f.preview]
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {!fields.length && <p className="ks-empty">{query ? "没有匹配的字段" : "暂无字段"}</p>}
          </div>
        </>
      )}
    </section>
  );
}

const maxPreviewPage = 50;

type Sample = { columns: string[]; rows: (string | null)[][]; more: boolean };
function Rows({
  id,
  table,
  version,
  busy,
  children,
}: {
  id: string;
  table: string;
  version: number;
  busy: boolean;
  children: ReactNode;
}) {
  const client = useQueryClient();
  const recovering = useRef<string>();
  const [page, go] = useState(1);
  const [word, set] = useState("");
  const [size, limit] = useState("20");
  const params = new URLSearchParams({
    table,
    page: String(page),
    page_size: size,
    word,
  });
  const request = params.toString();
  params.set("version", String(version));
  const q = useQuery({
    queryKey: ["db-rows", id, params.toString()],
    enabled: !busy,
    queryFn: async ({ signal }) => {
      try {
        const rows = await connector<Sample>(
          "/" + id + "/rows?" + params,
          "GET",
          undefined,
          signal,
        );
        if (!signal.aborted) recovering.current = undefined;
        return rows;
      } catch (error) {
        if (signal.aborted || !(error instanceof ApiError) || error.status !== 409) throw error;
        const conflict = new Error("表结构正在变化，请稍后重试预览");
        if (recovering.current === request) throw conflict;
        recovering.current = request;
        const queryKey = SyncLogKeys.catalog(id);
        await client.refetchQueries({ queryKey }, { cancelRefetch: false, throwOnError: true });
        // A new version changes the query key and loads the same page with the latest visibility rules.
        const latest = client.getQueryData<Catalog>(queryKey);
        if (!latest || latest.version === version) throw conflict;
        return null;
      }
    },
    retry: false,
    gcTime: 0,
  });
  function search(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    set(String(new FormData(e.currentTarget).get("word") ?? ""));
    go(1);
  }
  function flip(e: MouseEvent<HTMLButtonElement>) {
    go(Number(e.currentTarget.value));
  }
  function resize(e: ChangeEvent<HTMLSelectElement>) {
    limit(e.target.value);
    go(1);
  }
  return (
    <>
      <div className="db-view-tools">
        {children}
        <form className="form-field" onSubmit={search}>
          <input name="word" type="search" aria-label="搜索可见字段" placeholder="搜索可见字段" />
          <button aria-label="搜索">
            <Search size={14} />
          </button>
        </form>
      </div>
      <footer className="db-preview-pages">
        <select aria-label="每页行数" value={size} onChange={resize}>
          {[10, 20, 50].map((n) => (
            <option key={n} value={n}>
              {n} 行/页
            </option>
          ))}
        </select>
        <button
          type="button"
          aria-label="上一页"
          value={page - 1}
          disabled={page <= 1}
          onClick={flip}
        >
          <ChevronLeft size={15} />
        </button>
        {page}
        <button
          type="button"
          aria-label="下一页"
          value={page + 1}
          disabled={!q.data?.more || page >= maxPreviewPage}
          onClick={flip}
        >
          <ChevronRight size={15} />
        </button>
        {q.data?.more && page >= maxPreviewPage && (
          <small>最多预览前 {maxPreviewPage} 页，请缩小搜索词</small>
        )}
      </footer>
      {q.isError ? (
        <p role="alert">{sourceError(q.error)}</p>
      ) : !q.data ? (
        <p>正在加载样本…</p>
      ) : (
        <div className="ks-scroll">
          <table>
            <thead>
              <tr>
                {q.data.columns.map((n) => (
                  <th key={n}>{n}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {q.data.rows.map((row, i) => (
                <tr key={i}>
                  {row.map((x, j) => (
                    <td key={j}>{x ?? <small>NULL</small>}</td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
          {!q.data.rows.length && <p className="ks-empty">没有匹配的数据</p>}
        </div>
      )}
    </>
  );
}
