import { Input } from "@/components/ui/input";
import {
  Building2,
  Ellipsis,
  FolderClosed,
  UserRound,
  UserRoundPlus,
  Minus,
  Plus,
  Scan,
  ChevronRight,
  FolderPlus,
  Pencil,
  Trash2,
  Users,
} from "lucide-react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { type PointerEvent, type ReactNode, useRef, useEffect, useState } from "react";
import { AccountAvatar } from "../account-avatar";
import { FormDialog } from "../form-dialog";
import { apiEnvelope, readSession } from "../session";

export type Department = {
  id: string;
  name: string;
  parent_id: string | null;
  path?: string;
  depth?: number;
  description: string;
  member_count: number;
};
export const RoleLabels: Record<string, string> = {
  owner: "Owner",
  admin: "Admin",
  normal: "Editor",
  viewer: "Viewer",
};
export type Membership = {
  user_id: string;
  nickname: string;
  email: string;
  role: string;
  status: string;
  joined_at?: number;
  is_self?: boolean;
  avatar?: string;
  department_id: string | null;
  department_ids?: string[];
};
function MemberRows({
  teamPath,
  department,
  childrenById,
  tree,
}: {
  teamPath: string;
  department: Department;
  childrenById: Map<string, Department[]>;
  tree: boolean;
}) {
  const [page, setPage] = useState(1);
  const [result, setResult] = useState<{ members: Membership[]; total: number }>();
  const [error, setError] = useState(false);
  const [retry, setRetry] = useState(0);
  const first = useRef<HTMLLIElement>(null);
  const size = tree ? 8 : 20;
  useEffect(() => {
    const request = new AbortController();
    const params = new URLSearchParams({
      department_id: department.id,
      status: "1",
      page: String(page),
      page_size: String(size),
    });
    setResult(undefined);
    setError(false);
    apiEnvelope<Membership[]>(
      teamPath + "/users?" + params,
      { signal: request.signal },
      readSession(),
    )
      .then(({ data, total }) => {
        if (request.signal.aborted) return;
        setResult({ members: data, total: total ?? data.length });
      })
      .catch(() => {
        if (!request.signal.aborted) setError(true);
      });
    return () => request.abort();
  }, [teamPath, department.id, page, size, retry]);
  useEffect(() => {
    if (tree && result) first.current?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [result, tree]);
  if (error)
    return (
      <li className="dept-message" role="alert">
        成员加载失败 <button onClick={() => setRetry(retry + 1)}>重试</button>
      </li>
    );
  if (!result || !result.members.length)
    return (
      <li className="dept-message" role="status">
        {result ? "暂无成员" : "正在加载成员…"}
      </li>
    );
  const pages = Math.ceil(result.total / size);
  const descendants = new Map<string, string>();
  function collect(id: string) {
    for (const child of childrenById.get(id) ?? []) {
      if (descendants.has(child.id)) continue;
      descendants.set(child.id, child.name);
      collect(child.id);
    }
  }
  collect(department.id);
  return (
    <>
      {result.members.map((member, index) => {
        const name = member.nickname || member.email;
        const ids = new Set([...(member.department_ids ?? []), member.department_id]);
        const origin = ids.has(department.id)
          ? "直属"
          : Array.from(ids)
              .map((id) => id && descendants.get(id))
              .filter(Boolean)
              .join("、");
        return (
          <li key={member.user_id} ref={index === 0 ? first : undefined}>
            <div className="dept-person">
              <AccountAvatar profile={{ ...member, id: member.user_id }} />
              <span className="min-w-0">
                <span className="block truncate" title={name}>
                  {name}
                </span>
                {descendants.size > 0 && origin && (
                  <small className="block truncate text-text-secondary" title={origin}>
                    {origin}
                  </small>
                )}
              </span>
              {RoleLabels[member.role] && (
                <span
                  className="member-role rounded-md px-2 py-0.5 text-xs font-medium"
                  data-role={member.role}
                >
                  {RoleLabels[member.role]}
                </span>
              )}
            </div>
          </li>
        );
      })}
      {pages > 1 && (
        <li>
          <div className="dept-person-pages">
            <button disabled={page === 1} onClick={() => setPage(page - 1)}>
              上一页
            </button>
            <span>
              {page} / {pages}
            </span>
            <button disabled={page === pages} onClick={() => setPage(page + 1)}>
              下一页
            </button>
          </div>
        </li>
      )}
    </>
  );
}

export function departmentPath(items: Department[], item: Department) {
  const names: string[] = [item.name];
  const seen = new Set<string>([item.id]);
  let parentId = item.parent_id;
  while (parentId && !seen.has(parentId)) {
    seen.add(parentId);
    const parent = items.find((p) => p.id === parentId);
    if (!parent) break;
    names.unshift(parent.name);
    parentId = parent.parent_id;
  }
  return names.join(" / ");
}

const ViewKey = "zs.departmentView";
type View = "list" | "tree";

function DepartmentIcon() {
  return (
    <span className="dept-icon">
      <FolderClosed size={19} fill="currentColor" />
      <UserRound size={13} />
    </span>
  );
}

export function DepartmentDirectory({
  company,
  total,
  items,
  loading,
  busy,
  manage,
  teamPath,
  revision,
  edit,
  create,
  remove,
  assign,
}: {
  company: string;
  total?: number;
  items: Department[];
  loading: boolean;
  busy: boolean;
  manage: boolean;
  teamPath: string;
  revision: number;
  edit: (item: Department) => void;
  create: (id: string) => void;
  remove: (item: Department) => void;
  assign: (item: Department, addOnly: boolean) => void;
}) {
  const [mode, setMode] = useState<View>(() =>
    localStorage.getItem(ViewKey) === "tree" ? "tree" : "list",
  );
  const [query, setQuery] = useState("");
  const [parent, setParent] = useState("");
  const [collapsed, setCollapsed] = useState<string[]>([]);
  const [zoom, setZoom] = useState(100);
  const tree = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLDivElement>(null);
  const search = query.trim().toLowerCase();
  const byId = new Map(items.map((item) => [item.id, item]));
  const children = new Map<string, Department[]>();
  for (const item of items) {
    const key = item.parent_id ?? "";
    const siblings = children.get(key) ?? [];
    siblings.push(item);
    children.set(key, siblings);
  }
  const trail: Department[] = [];
  let current = byId.get(parent);
  while (current && !trail.includes(current)) {
    trail.unshift(current);
    current = byId.get(current.parent_id ?? "");
  }
  const matches = items.filter((item) => item.name.toLowerCase().includes(search));
  const visible = new Set<string>();
  if (search) {
    for (const item of matches) {
      let node: Department | undefined = item;
      while (node && !visible.has(node.id)) {
        visible.add(node.id);
        node = byId.get(node.parent_id ?? "");
      }
    }
  }
  const list = search ? matches : (children.get(trail.at(-1)?.id ?? "") ?? []);
  const selected = trail.at(-1);
  const members = selected ? (
    <MemberRows
      key={selected.id + ":" + revision}
      teamPath={teamPath}
      department={selected}
      childrenById={children}
      tree={mode === "tree"}
    />
  ) : null;
  function addMembers() {
    if (selected) assign(selected, true);
  }
  const addButton = manage && selected && (
    <button type="button" className="dept-add" disabled={busy} onClick={addMembers}>
      <UserRoundPlus size={16} />
      添加成员
    </button>
  );
  function choose(next: View) {
    setMode(next);
    localStorage.setItem(ViewKey, next);
  }
  function expand(id: string) {
    setCollapsed((ids) => ids.filter((key) => key !== id));
  }
  function openDepartment(id: string) {
    setParent(id);
    setQuery("");
  }
  function actions(item: Department) {
    if (!manage) return null;
    const blocked = children.has(item.id)
      ? "请先移动或删除子部门"
      : item.member_count
        ? "请先转移成员"
        : "";
    function addChild() {
      expand(item.id);
      create(item.id);
    }
    return (
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            className="workspace-row-action dept-more"
            aria-label={item.name + " 操作"}
            disabled={busy}
          >
            <Ellipsis size={16} />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          className="dept-menu"
          align="end"
          onCloseAutoFocus={(event) => event.preventDefault()}
        >
          {(item.depth ?? 1) < 8 && (
            <DropdownMenuItem onSelect={addChild}>
              <FolderPlus size={15} />
              创建子部门
            </DropdownMenuItem>
          )}
          <DropdownMenuItem onSelect={() => assign(item, true)}>
            <UserRoundPlus size={15} />
            添加成员
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => assign(item, false)}>
            <Users size={15} />
            管理成员
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => edit(item)}>
            <Pencil size={15} />
            修改或移动部门
          </DropdownMenuItem>
          <DropdownMenuItem disabled={!!blocked} title={blocked} onSelect={() => remove(item)}>
            <Trash2 size={15} />
            删除部门
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    );
  }
  function branches(id: string, showChildren = true): ReactNode {
    const showMembers = selected?.id === id;
    const nodes = showChildren
      ? (children.get(id) ?? []).filter((item) => !search || visible.has(item.id))
      : [];
    if (!nodes.length && !showMembers) return null;
    return (
      <ul>
        {showMembers && addButton && <li>{addButton}</li>}
        {showMembers && members}
        {nodes.map((item) => {
          const expanded = !!search || !collapsed.includes(item.id);
          function toggle() {
            if (expanded) setCollapsed((ids) => [...ids, item.id]);
            else expand(item.id);
          }
          return (
            <li key={item.id}>
              <div className="dept-node">
                <button
                  className="dept-label"
                  title={
                    item.name + (parent === item.id ? " · 收起成员" : " · 查看成员（含子部门）")
                  }
                  aria-expanded={parent === item.id}
                  onClick={() => setParent(parent === item.id ? "" : item.id)}
                >
                  <DepartmentIcon />
                  <span className="min-w-0">
                    <span className="block truncate">{item.name}</span>
                    <small>
                      {item.member_count} 人
                      {children.has(item.id) && " · " + children.get(item.id)?.length + " 个子部门"}
                    </small>
                  </span>
                </button>
                {actions(item)}
                {children.has(item.id) && !search && (
                  <button
                    className="dept-toggle"
                    aria-expanded={expanded}
                    aria-label={(expanded ? "收起" : "展开") + item.name}
                    onClick={toggle}
                  >
                    {expanded ? <Minus size={12} /> : <span>+{children.get(item.id)?.length}</span>}
                  </button>
                )}
              </div>
              {branches(item.id, expanded)}
            </li>
          );
        })}
      </ul>
    );
  }

  const treeVisible = mode === "tree" && !loading && matches.length > 0;
  useEffect(() => {
    const viewport = canvas.current;
    if (!treeVisible || !viewport) return;
    function zoomWheel(event: WheelEvent) {
      if (!event.ctrlKey || !event.deltaY) return;
      event.preventDefault();
      setZoom((value) =>
        event.deltaY < 0 ? Math.min(180, value + 10) : Math.max(Math.min(10, value), value - 10),
      );
    }
    viewport.addEventListener("wheel", zoomWheel, { passive: false });
    return () => viewport.removeEventListener("wheel", zoomWheel);
  }, [treeVisible]);
  const expandable = items.filter((item) => children.has(item.id)).map((item) => item.id);
  const allCollapsed = expandable.every((id) => collapsed.includes(id));
  function toggleAll() {
    setCollapsed(allCollapsed ? [] : expandable);
  }
  function fitTree() {
    const view = canvas.current,
      content = tree.current;
    if (!view || !content) return;
    const ratio = Math.min(
      (view.clientWidth - 12) / content.offsetWidth,
      (view.clientHeight - 58) / content.offsetHeight,
      1,
    );
    setZoom(Math.max(1, Math.floor(ratio * 100)));
    view.scrollTo(0, 0);
  }
  function resetTree() {
    setZoom(100);
    canvas.current?.scrollTo(0, 0);
  }
  function startPan(event: PointerEvent<HTMLDivElement>) {
    if (
      event.pointerType !== "mouse" ||
      event.button !== 0 ||
      !event.currentTarget.contains(event.target as Node) ||
      (event.target as Element).closest("button")
    )
      return;
    event.currentTarget.setPointerCapture(event.pointerId);
  }
  function pan(event: PointerEvent<HTMLDivElement>) {
    const box = event.currentTarget;
    if (box.hasPointerCapture(event.pointerId)) box.scrollBy(-event.movementX, -event.movementY);
  }
  return (
    <div className="dept-directory">
      <div className="dept-toolbar">
        <nav aria-label="部门路径">
          <button className="truncate" title={company} onClick={() => openDepartment("")}>
            {company}
          </button>
          {mode === "list" &&
            !search &&
            trail.map((item) => (
              <span key={item.id}>
                <ChevronRight size={14} />
                <button
                  className="truncate"
                  title={item.name}
                  onClick={() => openDepartment(item.id)}
                >
                  {item.name}
                </button>
              </span>
            ))}
        </nav>
        <Input
          type="search"
          placeholder="搜索部门"
          aria-label="搜索部门"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
        <div className="dept-modes" role="group" aria-label="部门视图">
          <button aria-pressed={mode === "list"} onClick={() => choose("list")}>
            列表视图
          </button>
          <button aria-pressed={mode === "tree"} onClick={() => choose("tree")}>
            树状视图
          </button>
        </div>
      </div>
      {loading || !matches.length ? (
        <p className="dept-empty">
          {loading
            ? "正在加载…"
            : search
              ? "未找到符合条件的部门"
              : manage
                ? "暂无部门，点击「新建部门」创建第一个部门。"
                : "暂无部门"}
        </p>
      ) : mode === "list" ? (
        <div className="dept-list">
          {list.length > 0 && (
            <div className="dept-row dept-header">
              <span>部门名称</span>
              <span>下级部门</span>
              <span title="含子部门，按成员去重">成员数</span>
              <span>操作</span>
            </div>
          )}
          {list.map((item) => {
            const nested = children.has(item.id);
            const detail =
              search && item.parent_id ? departmentPath(items, item) : item.description;
            function open() {
              openDepartment(item.id);
            }
            return (
              <div className="dept-row" key={item.id}>
                <button className="dept-label" onClick={open} title={item.name}>
                  <DepartmentIcon />
                  <span className="min-w-0">
                    <span className="block truncate">{item.name}</span>
                    {detail && (
                      <small className="block truncate" title={detail}>
                        {detail}
                      </small>
                    )}
                  </span>
                </button>
                <span className="text-text-secondary">{children.get(item.id)?.length ?? 0}</span>
                <button
                  data-empty={!item.member_count}
                  className="dept-count"
                  aria-label={"查看 " + item.name + " 成员"}
                  title="查看成员（含子部门）"
                  onClick={open}
                >
                  {item.member_count}
                </button>
                <div className="flex items-center justify-end">
                  {actions(item)}
                  <button
                    className="dept-open"
                    onClick={open}
                    aria-label={(nested ? "查看子部门 · " : "查看成员 · ") + item.name}
                  >
                    <ChevronRight size={16} />
                  </button>
                </div>
              </div>
            );
          })}
          {!search && selected && (
            <section className="dept-people">
              <div className="dept-people-heading">
                成员 · {selected.member_count} 人{children.has(selected.id) ? "（含子部门）" : ""}
                <div className="flex items-center gap-2">
                  {addButton}
                  {actions(selected)}
                </div>
              </div>
              <ul>{members}</ul>
            </section>
          )}
        </div>
      ) : (
        <div className="dept-chart">
          <div
            ref={canvas}
            className="dept-viewport"
            tabIndex={0}
            aria-label="部门树，可拖动查看，按住 Ctrl 滚轮缩放"
            title="拖动画布查看，按住 Ctrl 滚轮缩放"
            onPointerDown={startPan}
            onPointerMove={pan}
          >
            <div ref={tree} className="dept-tree" style={{ zoom: zoom / 100 }}>
              <div className="dept-root">
                <Building2 size={19} />
                <div className="min-w-0">
                  <strong className="block truncate" title={company}>
                    {company}
                  </strong>
                  <small>{total ?? "—"} 位成员</small>
                </div>
                {manage && (
                  <button
                    className="workspace-row-action"
                    title="新建一级部门"
                    aria-label="新建一级部门"
                    disabled={busy}
                    onClick={() => create("")}
                  >
                    <Plus size={16} />
                  </button>
                )}
              </div>
              {branches("")}
            </div>
          </div>
          <div className="dept-zoom">
            {expandable.length > 0 && !search && (
              <button className="dept-all" onClick={toggleAll}>
                {allCollapsed ? "全部展开" : "全部收起"}
              </button>
            )}
            <button aria-label="适应画布" title="适应画布" onClick={fitTree}>
              <Scan size={15} />
            </button>
            <button
              aria-label="缩小"
              disabled={zoom <= 10}
              onClick={() => setZoom(Math.max(10, zoom - 10))}
            >
              <Minus size={15} />
            </button>
            <button
              className="dept-reset"
              title="重置为 100%"
              aria-label="重置视图"
              onClick={resetTree}
            >
              {zoom}%
            </button>
            <button
              aria-label="放大"
              disabled={zoom >= 180}
              onClick={() => setZoom(Math.min(180, zoom + 10))}
            >
              <Plus size={15} />
            </button>
          </div>
        </div>
      )}
    </div>
  );
}

export function DepartmentMembers({
  teamPath,
  target,
  addOnly,
  items,
  busy,
  error,
  close,
  save,
}: {
  teamPath: string;
  target: Department;
  addOnly: boolean;
  items: Department[];
  busy: boolean;
  error: string;
  close: () => void;
  save: (add: string[], remove: string[]) => void;
}) {
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(1);
  const [people, setPeople] = useState<Membership[]>([]);
  const [total, setTotal] = useState(0);
  const [changes, setChanges] = useState<Record<string, boolean>>({});
  const [message, setMessage] = useState("");
  const size = 8;
  useEffect(() => {
    const request = new AbortController();
    const params = new URLSearchParams({
      status: "1",
      page: String(page),
      page_size: String(size),
      keywords: query.trim(),
    });
    setMessage("正在加载…");
    apiEnvelope<Membership[]>(
      teamPath + "/users?" + params,
      { signal: request.signal },
      readSession(),
    )
      .then((result) => {
        if (request.signal.aborted) return;
        setPeople(result.data);
        setTotal(result.total ?? result.data.length);
        setMessage(result.data.length ? "" : "暂无符合条件的成员");
      })
      .catch((reason) => {
        if (!request.signal.aborted) setMessage(reason.message || "加载失败");
      });
    return () => request.abort();
  }, [query, page, teamPath]);
  const ids = Object.keys(changes);
  return (
    <FormDialog
      title={(addOnly ? "添加成员 · " : "管理成员 · ") + target.name}
      submitLabel={addOnly ? "确认添加" : "保存"}
      busy={busy}
      container={window.parent.document.body}
      submitDisabled={!ids.length || ids.length > 100}
      error={ids.length > 100 ? "一次最多调整 100 位成员" : error}
      onDismiss={close}
      onSubmit={(event) => {
        event.preventDefault();
        save(
          ids.filter((id) => changes[id]),
          addOnly ? [] : ids.filter((id) => !changes[id]),
        );
      }}
    >
      <p>
        {addOnly
          ? "从当前企业选择成员，可多选。加入后保留原有部门。"
          : "勾选可加入本部门，取消勾选仅移出本部门，其他部门归属不变。"}
      </p>
      <input
        type="search"
        aria-label="搜索姓名或邮箱"
        placeholder="搜索姓名或邮箱"
        value={query}
        autoFocus
        onKeyDown={(e) => {
          if (e.key === "Enter") e.preventDefault();
        }}
        onChange={(e) => {
          setQuery(e.target.value);
          setPage(1);
        }}
      />
      <div className="department-picker">
        {message ||
          people.map((person) => {
            const assigned =
              person.department_id === target.id || !!person.department_ids?.includes(target.id);
            const id = person.user_id;
            return (
              <label key={id}>
                <input
                  type="checkbox"
                  disabled={busy || (addOnly && assigned)}
                  checked={changes[id] ?? assigned}
                  onChange={(event) => {
                    const next = { ...changes };
                    if (event.target.checked === assigned) delete next[id];
                    else next[id] = event.target.checked;
                    setChanges(next);
                  }}
                />
                <span>
                  {person.nickname}
                  <small>{person.email}</small>
                </span>
                <span>
                  {addOnly && assigned
                    ? "已加入"
                    : items.find((item) => item.id === person.department_id)?.name || "未分配"}
                </span>
              </label>
            );
          })}
      </div>
      <div className="department-pages">
        <span>
          {addOnly ? "已选择" : "已调整"} {ids.length} 人
        </span>
        <button
          className="button"
          type="button"
          disabled={page === 1}
          onClick={() => setPage(page - 1)}
        >
          上一页
        </button>
        {page} / {Math.max(1, Math.ceil(total / size))}
        <button
          className="button"
          type="button"
          disabled={page * size >= total}
          onClick={() => setPage(page + 1)}
        >
          下一页
        </button>
      </div>
    </FormDialog>
  );
}
