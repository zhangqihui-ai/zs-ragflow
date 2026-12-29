import { useQuery } from "@tanstack/react-query";
import { useState, type ChangeEvent, type MouseEvent, type FormEvent } from "react";
import { connector, sourceError } from "./external-api";
import type { Table, Catalog, Field } from "./database-model";

const modes = { show: "显示", mask: "脱敏", hide: "隐藏" };
export function Structure({
  id,
  cat,
  table,
  edit,
  save,
  busy,
}: {
  id: string;
  cat: Catalog;
  table: Table;
  edit: boolean;
  save: (cat: Catalog) => Promise<void>;
  busy: boolean;
}) {
  const [draft, set] = useState<Table>();
  const [data, preview] = useState(false);
  const t = draft ?? table;
  function change(e: ChangeEvent<HTMLInputElement | HTMLSelectElement>) {
    const { name, value, dataset } = e.currentTarget;
    if (dataset.index === undefined) set({ ...t, [name]: value });
    else {
      const val = name === "enabled" ? (e.currentTarget as HTMLInputElement).checked : value;
      set({
        ...t,
        fields: t.fields.map((f, i) => (i === Number(dataset.index) ? { ...f, [name]: val } : f)),
      });
    }
  }
  function start() {
    set(table);
  }
  function cancel() {
    set(undefined);
  }
  function apply() {
    if (
      t.fields.some((f, i) => f.enabled !== table.fields[i].enabled) &&
      !window.confirm("字段同步范围已变化，保存后暂停同步。继续保存？")
    )
      return;
    void save({ ...cat, tables: cat.tables.map((x) => (x === table ? t : x)) });
  }
  function view(e: MouseEvent<HTMLButtonElement>) {
    preview(e.currentTarget.value === "data");
  }
  function input(item: Table | Field, name: "label" | "note", i?: number) {
    return draft ? (
      <input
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
  return (
    <section className="db-structure">
      <div className="db-line">
        <strong>
          {t.name} {t.missing && "（已失效）"}
        </strong>
        <small>{t.comment}</small>
        {!draft && edit && !data && !t.missing && <button onClick={start}>编辑字段与备注</button>}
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
      </div>
      <div className="db-line">
        中文名 {input(t, "label")}　表备注 {input(t, "note")}
      </div>
      <div className="ks-steps">
        <button
          value="structure"
          disabled={!!draft}
          aria-current={!data ? "step" : undefined}
          onClick={view}
        >
          表结构
        </button>
        {edit && !t.missing && (
          <button
            disabled={!!draft}
            value="data"
            aria-current={data ? "step" : undefined}
            onClick={view}
          >
            表数据预览
          </button>
        )}
      </div>
      {data && edit ? (
        <Rows id={id} table={t.name} version={cat.version} />
      ) : (
        <>
          <small>预览脱敏和隐藏只影响样本展示，实际同步由字段开关控制。</small>

          <div className="ks-scroll">
            <table>
              <thead>
                <tr>
                  {[
                    "字段名",
                    "类型",
                    "主键",
                    "可空",
                    "原始注释",
                    "中文名",
                    "业务备注",
                    "同步",
                    "预览",
                  ].map((v) => (
                    <th key={v}>{v}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {t.fields.map((f, i) => (
                  <tr key={f.name}>
                    <td>
                      {f.name} {f.missing && "失效"}
                    </td>
                    <td>{f.type}</td>
                    <td>{f.pk ? "PK" : "—"}</td>
                    <td>{f.nullable ? "是" : "否"}</td>
                    <td>{f.comment || "—"}</td>
                    <td>{input(f, "label", i)}</td>
                    <td>{input(f, "note", i)}</td>
                    <td>
                      {cat.query ? (
                        "SQL"
                      ) : (
                        <input
                          aria-label={f.name + " 同步"}
                          name="enabled"
                          data-index={i}
                          disabled={!draft || f.missing}
                          type="checkbox"
                          checked={f.enabled}
                          onChange={change}
                        />
                      )}
                    </td>
                    <td>
                      {draft ? (
                        <select
                          name="preview"
                          aria-label={f.name + " 预览"}
                          data-index={i}
                          value={f.preview}
                          disabled={f.missing}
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
          </div>
        </>
      )}
    </section>
  );
}

const maxPreviewPage = 50;

type Sample = { columns: string[]; rows: (string | null)[][]; more: boolean };
function Rows({ id, table, version }: { id: string; table: string; version: number }) {
  const [page, go] = useState(1);
  const [word, set] = useState("");
  const [size, limit] = useState("20");
  const params = new URLSearchParams({
    table,
    version: String(version),
    page: String(page),
    page_size: size,
    word,
  });
  const q = useQuery({
    queryKey: ["db-rows", id, params.toString()],
    queryFn: ({ signal }) =>
      connector<Sample>("/" + id + "/rows?" + params, "GET", undefined, signal),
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
      <form className="db-line" onSubmit={search}>
        <input name="word" type="search" placeholder="搜索可见字段" />
        <button>搜索</button>
        <select value={size} onChange={resize}>
          {[10, 20, 50].map((n) => (
            <option key={n} value={n}>
              {n} 行
            </option>
          ))}
        </select>
        <button type="button" value={page - 1} disabled={page <= 1} onClick={flip}>
          上一页
        </button>
        {page}
        <button
          type="button"
          value={page + 1}
          disabled={!q.data?.more || page >= maxPreviewPage}
          onClick={flip}
        >
          下一页
        </button>
        {q.data?.more && page >= maxPreviewPage && (
          <small>最多预览前 {maxPreviewPage} 页，请缩小搜索词</small>
        )}
      </form>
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
