import { useState, type ChangeEvent, type MouseEvent } from "react";
import { Dialog } from "./dialogs";
import { writeBook } from "./workbook-api";
import { sourceError } from "./external-api";

type Preview = {
  Changes: string[] | null;
  Skipped: string[] | null;
  Conflicts: string[] | null;
  Version: number;
  Signature: string;
  File: string;
};
export function Remarks({
  id,
  name,
  database,
  refresh,
}: {
  id: string;
  name: string;
  database?: boolean;
  refresh: () => void;
}) {
  const [visible, open] = useState(false);
  const [file, choose] = useState<File>();
  const [enabled, include] = useState(false);
  const [preview, set] = useState<Preview>();
  const [busy, wait] = useState(false);
  const [error, report] = useState("");
  function show() {
    open(true);
  }
  function close() {
    open(false);
    choose(undefined);
    set(undefined);
    include(false);
    report("");
  }
  function change(e: ChangeEvent<HTMLInputElement>) {
    set(undefined);
    report("");
    if (e.target.type === "checkbox") include(e.target.checked);
    else choose(e.target.files?.[0]);
  }
  async function run(e: MouseEvent<HTMLButtonElement>) {
    const Action = e.currentTarget.value;
    const download = Action === "xlsx" || Action === "json";
    wait(true);
    report("");
    try {
      const result = await writeBook<Preview>(
        "/" + id + "/notes/" + (database ? "database" : "book"),
        { Action, Confirm: enabled, Revision: preview?.Version, Signature: preview?.Signature },
        download ? undefined : file,
      );
      if (download) {
        const a = document.createElement("a");
        a.download = name + "-备注." + Action;
        a.href = URL.createObjectURL(
          new Blob([Uint8Array.from(atob(result.File), (x) => x.charCodeAt(0))]),
        );
        a.click();
        setTimeout(() => URL.revokeObjectURL(a.href), 3000);
      } else if (Action === "apply") {
        refresh();
        close();
      } else set(result);
    } catch (e) {
      report(sourceError(e));
    } finally {
      wait(false);
    }
  }
  return (
    <>
      <button onClick={show}>备注管理</button>
      {visible && (
        <Dialog title="备注管理" close={close} busy={busy}>
          <p>
            每张表在「表备注」中填写一次。可单独导入任一工作表，空白保留原值。灰色列仅用于核对。
          </p>
          <fieldset className="db-form" disabled={busy}>
            <div className="db-line">
              <button value="xlsx" onClick={run}>
                导出 Excel 模板
              </button>
              <button value="json" onClick={run}>
                导出 JSON
              </button>
            </div>
            <input type="file" accept=".xlsx,.json" onChange={change} />
            <div className="ks-options">
              <label>
                <input type="checkbox" checked={enabled} onChange={change} />
                同时导入字段启用状态
              </label>
            </div>
            {enabled && database && <p>字段启停发生变化后需要手动恢复同步。</p>}
            {preview && (
              <div className="wb-preview">
                <strong>
                  待更新 {preview.Changes?.length ?? 0} · 跳过 {preview.Skipped?.length ?? 0} · 冲突{" "}
                  {preview.Conflicts?.length ?? 0}
                </strong>
                {[preview.Conflicts, preview.Skipped, preview.Changes].map((items, i) =>
                  items?.map((s, j) => <p key={i + ":" + j}>{s}</p>),
                )}
              </div>
            )}
            {error && <p role="alert">{error}</p>}
            <footer>
              <button disabled={!file} value="preview" onClick={run}>
                预览导入
              </button>
              <button
                className="ks-primary"
                disabled={!preview?.Changes?.length || !!preview.Conflicts?.length}
                value="apply"
                onClick={run}
              >
                确认导入
              </button>
            </footer>
          </fieldset>
        </Dialog>
      )}
    </>
  );
}
