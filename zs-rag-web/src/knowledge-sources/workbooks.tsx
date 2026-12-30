import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearchParams } from "react-router";
import { useState, type MouseEvent, type ChangeEvent } from "react";
import { Sheet as SheetIcon, Table2, Upload } from "lucide-react";
import { DetailNavigation } from "./detail-navigation";
import { tablesPath } from "../library-routes";
import { Associations, Dialog } from "./dialogs";
import { linkFiles } from "./files-api";
import { sourceError } from "./external-api";
import { Remarks } from "./remarks";
import { readBook, writeBook, type Summary, type Book, type Sheet } from "./workbook-api";
import { SheetPanel } from "./sheet-panel";
import { scopedStorageKey } from "./storage-scope";
import "./workbooks.css";

function href(id: string, q = "") {
  return tablesPath + "?" + new URLSearchParams({ id, q });
}
export function useBooks() {
  return useQuery({
    queryKey: ["books"],
    queryFn: ({ signal }) => readBook<Summary[]>("", signal),
    retry: false,
    gcTime: 0,
  });
}
export function BookList({ query }: { query: ReturnType<typeof useBooks> }) {
  const [params, set] = useSearchParams();
  const word = params.get("q") || "";
  function change(e: ChangeEvent<HTMLInputElement>) {
    set({ q: e.target.value }, { replace: true });
  }
  const books = query.data?.filter((b) => b.name.toLowerCase().includes(word.toLowerCase()));
  return (
    <>
      <div className="db-line">
        <input
          type="search"
          className="wb-search"
          placeholder="搜索工作簿"
          value={word}
          onChange={change}
        />
      </div>
      {query.isError ? (
        <p role="alert">{sourceError(query.error)}</p>
      ) : !books ? (
        <p>正在加载…</p>
      ) : !books.length ? (
        <div className="ks-empty">
          <SheetIcon size={32} />
          <h2>{word ? "未找到工作簿" : "暂无结构化表格"}</h2>从 Excel 或 CSV
          导入工作表，设置表头、字段和备注。
        </div>
      ) : (
        <div className="ks-connections">
          <section className="ks-provider" aria-label="工作簿">
            {books.map((b) => (
              <article key={b.id} className="ks-connection ks-database-card wb-card">
                <div className="db-card">
                  <div className="ks-card-title">
                    <div className="ks-source-name">
                      <div className="ks-database-engine">
                        <SheetIcon aria-hidden="true" />
                        {/\.csv$/i.test(b.name) ? "CSV" : "Excel"}
                      </div>
                      <strong className="truncate">{b.name}</strong>
                    </div>
                    <span>V{b.number}</span>
                  </div>
                  <dl className="ks-external-metrics">
                    <div>
                      <dt>工作表</dt>
                      <dd>{b.count} 个</dd>
                    </div>
                    <div>
                      <dt>数据行数</dt>
                      <dd>{b.rows.toLocaleString("zh-CN")} 行</dd>
                    </div>
                  </dl>
                </div>
                <div className="ks-card-actions">
                  <Link
                    className="ks-database-view"
                    to={href(b.id, word)}
                    title={b.name}
                    aria-label={"查看表 · " + b.name}
                  >
                    <Table2 size={14} />
                    查看表
                  </Link>
                </div>
              </article>
            ))}
          </section>
        </div>
      )}
    </>
  );
}

export function ImportBook({ book, refresh }: { book?: Book; refresh?: () => void }) {
  const [visible, open] = useState(false);
  const [file, set] = useState<File>();
  const [preview, view] = useState<{ signature: string; changes: string[] }>();
  const [agree, confirm] = useState(false);
  const [busy, wait] = useState(false);
  const [error, report] = useState("");
  const navigate = useNavigate();
  const client = useQueryClient();
  function show() {
    open(true);
  }
  function close() {
    open(false);
    set(undefined);
    view(undefined);
    report("");
    confirm(false);
  }
  function select(e: ChangeEvent<HTMLInputElement>) {
    set(e.target.files?.[0]);
    view(undefined);
    confirm(false);
    report("");
  }
  function check(e: ChangeEvent<HTMLInputElement>) {
    confirm(e.target.checked);
  }
  async function upload() {
    if (!file) return;
    wait(true);
    report("");
    try {
      if (book && !preview) {
        view(await writeBook("/" + book.id, { Action: "preview", Revision: book.revision }, file));
        return;
      }
      const { id } = await writeBook<{ id: string }>(
        book ? "/" + book.id : "",
        {
          Action: book ? "activate" : "create",
          Revision: book?.revision,
          Signature: preview?.signature,
          Confirm: true,
        },
        file,
      );
      void client.invalidateQueries({ queryKey: ["books"] });
      refresh?.();
      close();
      if (!book) navigate(href(id));
    } catch (e) {
      report(sourceError(e));
    } finally {
      wait(false);
    }
  }
  const conflict = preview?.changes.some((x) => x.includes("冲突"));
  const title = book ? "上传新版本" : "导入表格";
  return (
    <>
      <button className={book ? "" : "ks-primary"} onClick={show}>
        <Upload size={15} />
        {title}
      </button>
      {visible && (
        <Dialog title={title} close={close} busy={busy}>
          <p>支持 .xlsx 多工作表和 UTF-8 CSV，最大 12 MiB，每张表最多 20,001 行、256 列。</p>
          <fieldset className="db-form" disabled={busy}>
            <input type="file" accept=".csv,.xlsx" onChange={select} />
            {preview && (
              <>
                <p>
                  按工作表名与原始列名继承设置，无表头按位置匹配。保留知识库关联和上一版，已解析文档需重新解析。
                </p>
                <div className="wb-preview">
                  {preview.changes.map((x, i) => (
                    <p key={i}>{x}</p>
                  ))}
                </div>
                {conflict && (
                  <div className="ks-options">
                    <label>
                      <input type="checkbox" checked={agree} onChange={check} />
                      已核对冲突，接受上述匹配结果
                    </label>
                  </div>
                )}
              </>
            )}
            {error && <p role="alert">{error}</p>}
            <footer>
              <button
                disabled={!file || (conflict && !agree)}
                onClick={upload}
                className="ks-primary"
              >
                {busy ? "处理中…" : preview ? "确认换版" : book ? "预览变更" : "确认导入"}
              </button>
            </footer>
          </fieldset>
        </Dialog>
      )}
    </>
  );
}

export function Workbook({ id, viewer }: { id: string; viewer: boolean }) {
  const client = useQueryClient();
  const [params, set] = useSearchParams();
  const navigate = useNavigate();
  const [modal, open] = useState("");
  const [busy, wait] = useState(false);
  const [error, report] = useState("");
  const [chosen, pick] = useState<{ id: string; name: string }[]>([]);
  const [name, rename] = useState("");
  const q = useQuery({
    queryKey: ["book", id],
    queryFn: ({ signal }) => readBook<Book>("/" + id, signal),
    retry: false,
    gcTime: 0,
  });
  const b = q.data;
  function refresh() {
    void client.invalidateQueries({ queryKey: ["book", id] });
    void client.invalidateQueries({ queryKey: ["books"] });
  }
  function show(e: MouseEvent<HTMLButtonElement>) {
    open(e.currentTarget.value);
    rename(b!.name);
    pick(Object.entries(b!.Links).map(([id, name]) => ({ id, name })));
  }
  function close() {
    open("");
    report("");
  }
  function change(e: ChangeEvent<HTMLInputElement>) {
    rename(e.target.value);
  }
  async function apply() {
    if (!b) return;
    wait(true);
    report("");
    try {
      if (modal === "bind")
        await linkFiles(
          [id],
          chosen.map((x) => x.id),
          true,
          new AbortController().signal,
        );
      else
        await writeBook("/" + id, {
          Action: modal,
          Revision: b.revision,
          Name: name,
          Confirm: true,
        });
      if (modal === "delete") {
        navigate(tablesPath, { replace: true });
        void client.invalidateQueries({ queryKey: ["books"] });
      } else refresh();
      close();
    } catch (e) {
      report(sourceError(e));
    } finally {
      wait(false);
    }
  }
  const sheetKey = scopedStorageKey("book-sheet", id);
  function select(e: MouseEvent<HTMLButtonElement>) {
    sessionStorage.setItem(sheetKey, e.currentTarget.value);
    set({ id, q: params.get("q") ?? "", sheet_id: e.currentTarget.value }, { replace: true });
  }
  if (!b)
    return (
      <div className="library-page ks">
        <Link to={tablesPath + "?" + new URLSearchParams({ q: params.get("q") ?? "" })}>
          返回表格
        </Link>
        {q.isError ? sourceError(q.error) : "正在加载工作簿…"}
      </div>
    );
  const sheet =
    b.Sheets.find((s) => s.Name === (params.get("sheet_id") || sessionStorage.getItem(sheetKey))) ??
    b.Sheets[0];
  const writable = !viewer && !b.ReadOnly;
  return (
    <div className="library-page ks db-page wb-page">
      <div className="ks-top">
        <DetailNavigation
          to={tablesPath + "?" + new URLSearchParams({ q: params.get("q") ?? "" })}
          label="表格"
          name={b.name}
          badge={"V" + b.Number}
        />
        {writable && (
          <div className="db-line">
            <button onClick={show} value="bind">
              关联知识库 ({Object.keys(b.Links).length})
            </button>
            <Remarks id={id} name={b.name} refresh={refresh} />
            <ImportBook book={b} refresh={refresh} />
            {b.Undo && (
              <button onClick={show} value="undo">
                撤回上一版
              </button>
            )}
            <button value="rename" onClick={show}>
              重命名
            </button>
            <button value="delete" onClick={show}>
              删除
            </button>
          </div>
        )}
      </div>
      <div className="db-split">
        <aside>
          <strong>工作表 · {b.Sheets.length}</strong>
          <div>
            {b.Sheets.map((s: Sheet) => (
              <button
                className="wb-sheet"
                value={s.Name}
                key={s.Name}
                aria-current={sheet === s ? "true" : undefined}
                onClick={select}
              >
                {s.Name} {s.Label}
                <small>
                  {s.Rows} 行 · {s.Width} 列
                </small>
              </button>
            ))}
          </div>
        </aside>
        <SheetPanel
          key={sheet.Name + ":" + b.revision}
          sheet={sheet}
          book={b}
          writable={writable}
          refresh={refresh}
        />
      </div>
      {modal && (
        <Dialog
          title={
            (
              {
                rename: "重命名",
                bind: "关联知识库",
                delete: "删除工作簿",
                undo: "撤回上一版",
              } as Record<string, string>
            )[modal]
          }
          close={close}
          busy={busy}
        >
          {modal === "bind" ? (
            <Associations chosen={chosen} setChosen={pick} replace />
          ) : modal === "rename" ? (
            <input value={name} onChange={change} />
          ) : (
            <p>
              {modal === "delete"
                ? "删除工作簿及保留的历史版本？此操作无法撤销。"
                : "将恢复上一版本及其字段设置，当前版本会被移除。保留知识库关联，已解析文档需重新解析。"}
            </p>
          )}
          {error && <p role="alert">{error}</p>}
          <footer>
            <button disabled={busy} onClick={close}>
              取消
            </button>
            <button className="ks-primary" disabled={busy} onClick={apply}>
              确认
            </button>
          </footer>
        </Dialog>
      )}
    </div>
  );
}
