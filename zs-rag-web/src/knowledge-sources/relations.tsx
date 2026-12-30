import { useRef, useState, type MouseEvent, type PointerEvent, type ChangeEvent } from "react";
import { Dialog } from "./dialogs";
import { validLink, type Catalog, type Relation, type Table } from "./database-model";

export function Relations({
  cat,
  current,
  edit,
  diagram,
  close,
  save,
  busy,
  error,
}: {
  cat: Catalog;
  current?: string;
  edit: boolean;
  diagram: boolean;
  close: () => void;
  save: (cat: Catalog) => Promise<boolean>;
  busy: boolean;
  error: string;
}) {
  const [only, filter] = useState(false);
  const [draft, set] = useState<Relation>();
  const [index, position] = useState(-1);
  const available = cat.tables.filter((t) => !t.missing);
  const links = cat.relations.filter((r) => !only || r.from === current || r.to === current);
  const names = new Set([current, ...links.flatMap((r) => [r.from, r.to])]);
  function toggle() {
    filter(!only);
  }
  function start(e: MouseEvent<HTMLButtonElement>) {
    const i = Number(e.currentTarget.value);
    position(i);
    set(
      cat.relations[i] ?? {
        from: current ?? "",
        field: "",
        to: "",
        ref: "",
        kind: "N:1",
        note: "",
      },
    );
  }
  function cancel() {
    set(undefined);
  }
  function remove(e: MouseEvent<HTMLButtonElement>) {
    const i = Number(e.currentTarget.value);
    if (window.confirm("确认删除这条业务关系？"))
      void save({ ...cat, relations: cat.relations.filter((_, j) => i !== j) });
  }
  function apply() {
    if (!draft) return;
    const relations = [...cat.relations];
    if (index < 0) relations.push(draft);
    else relations[index] = draft;
    void save({ ...cat, relations });
  }
  function change(e: ChangeEvent<HTMLSelectElement | HTMLInputElement>) {
    if (!draft) return;
    const { name, value } = e.target;
    const next = { ...draft, [name]: value };
    if (name === "from") next.field = "";
    if (name === "to") next.ref = "";
    set(next);
  }
  function control(name: keyof Relation, label: string, options: string[]) {
    return (
      <label>
        {label}
        <select name={name} value={String(draft?.[name] ?? "")} onChange={change}>
          <option value="">请选择</option>
          {options.map((x) => (
            <option key={x}>{x}</option>
          ))}
        </select>
      </label>
    );
  }
  function fields(name: string) {
    return (
      available
        .find((t) => t.name === name)
        ?.fields.filter((f) => !f.missing)
        .map((f) => f.name) ?? []
    );
  }
  return (
    <Dialog title={diagram ? "ER 图" : "表关系管理"} close={close} busy={busy}>
      <div className="db-line">
        <label>
          <input type="checkbox" checked={only} onChange={toggle} />
          仅看当前表关系
        </label>
        {!diagram && edit && !draft && (
          <button onClick={start} value="-1">
            新增业务关系
          </button>
        )}
      </div>
      {diagram ? (
        <Diagram
          tables={available.filter((t) => !only || names.has(t.name))}
          links={links.filter((r) => validLink(available, r))}
        />
      ) : (
        <>
          <p>真实外键只读。业务关系仅用于描述，不执行 JOIN。</p>
          {draft ? (
            <fieldset disabled={busy} className="db-form">
              <div className="db-pair">
                {control(
                  "from",
                  "源表",
                  available.map((t) => t.name),
                )}
                {control("field", "源字段", fields(draft.from))}
                {control(
                  "to",
                  "目标表",
                  available.map((t) => t.name),
                )}
                {control("ref", "目标字段", fields(draft.to))}
              </div>
              {control("kind", "关系", ["1:1", "1:N", "N:1"])}
              <label>
                说明
                <input name="note" value={draft.note} onChange={change} />
              </label>
              <footer>
                <button onClick={cancel}>取消</button>
                <button
                  className="ks-primary"
                  disabled={!validLink(available, draft)}
                  onClick={apply}
                >
                  保存关系
                </button>
              </footer>
            </fieldset>
          ) : links.length ? (
            links.map((r) => {
              const i = cat.relations.indexOf(r);
              return (
                <div key={i} className="ks-log">
                  <strong>
                    {r.from}.{r.field}　{r.kind}　{r.to}.{r.ref}
                  </strong>
                  <p>
                    {r.physical ? "物理外键" : "业务关系"}{" "}
                    {validLink(available, r) ? "" : "· 已失效"} {r.note}
                  </p>
                  {!r.physical && edit && (
                    <div className="db-line">
                      <button value={i} onClick={start} disabled={busy}>
                        编辑
                      </button>
                      <button value={i} onClick={remove} disabled={busy}>
                        删除
                      </button>
                    </div>
                  )}
                </div>
              );
            })
          ) : (
            <p>暂无关系</p>
          )}
          {error && <p role="alert">{error}</p>}
        </>
      )}
    </Dialog>
  );
}

function Diagram({ tables, links }: { tables: Table[]; links: Relation[] }) {
  const [zoom, scale] = useState(100);
  const [full, expand] = useState(false);
  const viewport = useRef<HTMLDivElement>(null);
  const drag = useRef({ x: 0, y: 0 });
  const columns = Math.max(1, Math.ceil(Math.sqrt(tables.length)));
  const heights = Array<number>(columns).fill(26);
  const nodes = tables.map((t, i) => {
    const col = i % columns,
      x = 32 + col * 324,
      y = heights[col];
    const fields = t.fields.filter((f) => !f.missing);
    heights[col] += 84 + 26 * fields.length;
    return { x, y, fields, name: t.name };
  });
  const lookup = new Map(nodes.map((n) => [n.name, n]));
  const width = columns * 324 + 32,
    height = Math.max(...heights);
  function resize(e: MouseEvent<HTMLButtonElement>) {
    const v = viewport.current!;
    const value = e.currentTarget.value;
    const fit = Math.floor(100 * Math.min(v.clientWidth / width, v.clientHeight / height));
    scale(
      Math.min(
        300,
        Math.max(25, value === "fit" ? fit : value === "reset" ? 100 : zoom + Number(value)),
      ),
    );
    if (value === "reset" || value === "fit") v.scrollTo(0, 0);
  }
  function toggle() {
    expand(!full);
  }
  function start(e: PointerEvent<HTMLDivElement>) {
    e.currentTarget.setPointerCapture(e.pointerId);
    drag.current = {
      x: e.clientX + e.currentTarget.scrollLeft,
      y: e.clientY + e.currentTarget.scrollTop,
    };
  }
  function move(e: PointerEvent<HTMLDivElement>) {
    if (e.currentTarget.hasPointerCapture(e.pointerId))
      e.currentTarget.scrollTo(drag.current.x - e.clientX, drag.current.y - e.clientY);
  }
  return (
    <div className="db-diagram" data-full={full}>
      <div className="db-line">
        <button value="-25" onClick={resize} disabled={zoom <= 25}>
          −
        </button>
        <strong>{zoom}%</strong>
        <button value="25" onClick={resize} disabled={zoom >= 300}>
          ＋
        </button>
        <button value="fit" onClick={resize}>
          适应画布
        </button>
        <button value="reset" onClick={resize}>
          重置
        </button>
        <button onClick={toggle}>{full ? "退出全屏" : "全屏"}</button>
        <small>实线为外键，虚线为业务关系</small>
      </div>
      <div className="db-canvas" ref={viewport} onPointerDown={start} onPointerMove={move}>
        <svg
          width={(width * zoom) / 100}
          height={(height * zoom) / 100}
          viewBox={"0 0 " + width + " " + height}
        >
          {links.map((r, i) => {
            const a = lookup.get(r.from)!,
              b = lookup.get(r.to)!;
            const x = a.x + (a.x <= b.x ? 232 : 0),
              end = b.x + (b.x <= a.x ? 232 : 0);
            const y = a.y + 49 + 26 * a.fields.findIndex((f) => f.name === r.field),
              bottom = b.y + 49 + 26 * b.fields.findIndex((f) => f.name === r.ref);
            const mid = x === end ? x + 36 : (x + end) / 2;
            return (
              <g key={i} fill="var(--nav-active-text)">
                <title>
                  {r.from}.{r.field} → {r.to}.{r.ref} {r.note}
                </title>
                <path
                  d={"M" + x + " " + y + " H" + mid + " V" + bottom + " H" + end}
                  stroke="currentColor"
                  fill="none"
                  strokeDasharray={r.physical ? undefined : "5 4"}
                />
                <text x={mid} y={(y + bottom) / 2 - 4} fontSize={11}>
                  {r.kind}
                </text>
              </g>
            );
          })}
          {nodes.map((n) => (
            <g
              key={n.name}
              transform={"translate(" + n.x + " " + n.y + ")"}
              fill="var(--ink)"
              fontSize={13}
            >
              <rect
                width={232}
                height={42 + 26 * n.fields.length}
                rx={8}
                stroke="var(--border)"
                fill="var(--surface)"
              />
              <text x={12} y={23} fontWeight={600}>
                <title>{n.name}</title>
                {n.name.slice(0, 24)}
              </text>
              {n.fields.map((f, j) => (
                <text key={f.name} x={12} y={54 + 26 * j}>
                  <title>{f.name + " · " + f.type}</title>
                  {f.pk ? "PK  " : ""}
                  {f.name.slice(0, 22)}
                </text>
              ))}
            </g>
          ))}
        </svg>
      </div>
    </div>
  );
}
