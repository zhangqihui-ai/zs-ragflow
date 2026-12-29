import { useState, type ChangeEvent, type MouseEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import { writeBook, type Book, type Sheet } from "./workbook-api";
import { sourceError } from "./external-api";
type Rows = { rows: { Line: number; Values: string[] | null }[]; total: number };
const Types = ["自动", "文本", "整数", "小数", "日期", "日期时间", "布尔值"];
const Views = ["表结构", "表数据", "设置表头"];
export function SheetPanel({
  sheet,
  book,
  writable,
  refresh,
}: {
  sheet: Sheet;
  book: Book;
  writable: boolean;
  refresh: () => void;
}) {
  const [view, show] = useState(0);
  const [draft, set] = useState(sheet);
  const [page, go] = useState(1);
  const [word, search] = useState("");
  const [busy, wait] = useState(false);
  const [error, report] = useState("");
  const path = "/" + book.id;
  const request = { Revision: book.revision, Sheet: sheet.Name };
  const visibleFields = sheet.Fields.filter((f) => f.Enabled);
  const q = useQuery({
    queryKey: ["book-rows", book.id, book.revision, sheet.Name, view, page, word],
    enabled: writable && (view === 2 || (view === 1 && visibleFields.length > 0)),
    queryFn: ({ signal }) =>
      writeBook<Rows>(
        path,
        { ...request, Action: "rows", Page: page, Confirm: view === 2, Word: word },
        undefined,
        signal,
      ),
    retry: false,
    gcTime: 0,
  });
  function change(e: ChangeEvent<HTMLInputElement | HTMLSelectElement>) {
    const { name, value, dataset } = e.target;
    if (dataset.index === undefined)
      set({ ...draft, [name]: name === "Header" ? Number(value) : value });
    else
      set({
        ...draft,
        Fields: draft.Fields.map((f, i) =>
          i === Number(dataset.index)
            ? { ...f, [name]: name === "Enabled" ? (e.target as HTMLInputElement).checked : value }
            : f,
        ),
      });
  }
  function switchView(e: MouseEvent<HTMLButtonElement>) {
    show(Number(e.currentTarget.value));
    go(1);
    search("");
  }
  function header(e: MouseEvent<HTMLButtonElement>) {
    set({ ...draft, Header: Number(e.currentTarget.value) });
  }
  function flip(e: MouseEvent<HTMLButtonElement>) {
    go(Number(e.currentTarget.value));
  }
  function filter(e: ChangeEvent<HTMLInputElement>) {
    go(1);
    search(e.target.value);
  }
  async function save() {
    wait(true);
    report("");
    try {
      await writeBook(path, {
        ...request,
        Action: "settings",
        Header: draft.Header,
        Label: draft.Label,
        Note: draft.Note,
        Fields: draft.Fields.map(({ Label, Note, Type, Enabled }) => ({
          Label,
          Note,
          Type,
          Enabled,
        })),
      });
      refresh();
    } catch (e) {
      report(sourceError(e));
    } finally {
      wait(false);
    }
  }
  return (
    <section className="db-structure">
      <div className="db-line">
        <strong>{sheet.Name}</strong>
        <small>
          {sheet.Rows} 行 · {sheet.Width} 列 ·{" "}
          {sheet.Header ? "表头第 " + sheet.Header + " 行" : "无表头"}
        </small>
        {writable && (
          <button disabled={busy || draft === sheet} className="ks-primary" onClick={save}>
            保存设置
          </button>
        )}
      </div>
      <div className="db-line">
        <label>
          表中文名 <input name="Label" value={draft.Label} disabled={!writable} onChange={change} />
        </label>
        <label>
          表备注 <input name="Note" value={draft.Note} disabled={!writable} onChange={change} />
        </label>
      </div>
      {error && <p role="alert">{error}</p>}
      <div className="ks-steps">
        {Views.slice(0, writable ? 3 : 1).map((s, i) => (
          <button
            key={s}
            value={i}
            aria-current={view === i ? "step" : undefined}
            onClick={switchView}
          >
            {s}
          </button>
        ))}
      </div>
      {!sheet.Width ? (
        <p className="ks-empty">空工作表</p>
      ) : view === 0 ? (
        <div className="ks-scroll">
          <table>
            <thead>
              <tr>
                {["原字段名", "字段中文名", "类型", "字段备注", "启用", "异常"].map((x) => (
                  <th key={x}>{x}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {draft.Fields.map((f, i) => (
                <tr key={i}>
                  <td>{f.Name}</td>
                  <td>
                    <input
                      aria-label={f.Name + " 中文名"}
                      name="Label"
                      value={f.Label}
                      data-index={i}
                      disabled={!writable}
                      onChange={change}
                    />
                  </td>
                  <td>
                    <select
                      aria-label={f.Name + " 类型"}
                      name="Type"
                      value={f.Type}
                      data-index={i}
                      disabled={!writable}
                      onChange={change}
                    >
                      {Types.map((x) => (
                        <option key={x} value={x}>
                          {x === "自动" ? "自动 · " + f.Inferred : x}
                        </option>
                      ))}
                    </select>
                  </td>
                  <td>
                    <input
                      aria-label={f.Name + " 备注"}
                      name="Note"
                      value={f.Note}
                      data-index={i}
                      disabled={!writable}
                      onChange={change}
                    />
                  </td>
                  <td>
                    <input
                      type="checkbox"
                      aria-label={f.Name + " 启用"}
                      name="Enabled"
                      checked={f.Enabled}
                      data-index={i}
                      disabled={!writable}
                      onChange={change}
                    />
                  </td>
                  <td>
                    {f.Invalid ? (
                      <details>
                        <summary>{f.Invalid} 项</summary>
                        {f.Examples?.map((s) => (
                          <p key={s}>{s}</p>
                        ))}
                      </details>
                    ) : (
                      "—"
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <>
          <div className="db-line">
            {view === 2 ? (
              <>
                <label>
                  表头行{" "}
                  <input
                    name="Header"
                    type="number"
                    min="0"
                    max="20001"
                    value={draft.Header}
                    onChange={change}
                  />
                </label>
                <button value="0" onClick={header}>
                  无表头
                </button>
                <small>点击原始行号选取表头，保存后按原列保留设置。</small>
              </>
            ) : (
              <input type="search" placeholder="搜索原始值" value={word} onChange={filter} />
            )}
            <button value={page - 1} onClick={flip} disabled={page === 1}>
              上一页
            </button>
            第 {page} 页
            <button value={page + 1} onClick={flip} disabled={page * 20 >= (q.data?.total ?? 0)}>
              下一页
            </button>
          </div>
          {view === 1 && !visibleFields.length ? (
            <p className="ks-empty">请在表结构中启用至少一个字段</p>
          ) : q.isError ? (
            <p role="alert">{sourceError(q.error)}</p>
          ) : !q.data ? (
            <p>正在加载…</p>
          ) : (
            <div className="ks-scroll">
              <table>
                <thead>
                  <tr>
                    <th>原始行号</th>
                    {(view === 2 ? sheet.Fields : visibleFields).map((f, i) => (
                      <th key={i}>{view === 2 ? "列 " + (i + 1) : f.Label || f.Name}</th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {q.data.rows.map((r) => (
                    <tr key={r.Line} data-selected={view === 2 && draft.Header === r.Line}>
                      <td>
                        {view === 2 ? (
                          <button
                            disabled={!r.Values?.some((v) => v.trim())}
                            onClick={header}
                            value={r.Line}
                          >
                            {r.Line}
                          </button>
                        ) : (
                          r.Line
                        )}
                      </td>
                      {(view === 2 ? sheet.Fields : visibleFields).map((_, i) => (
                        <td key={i}>{r.Values?.[i]}</td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
              {!q.data.rows.length && <p className="ks-empty">暂无数据</p>}
            </div>
          )}
        </>
      )}
    </section>
  );
}
