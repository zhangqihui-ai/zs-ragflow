import { Input } from "@/components/ui/input";
import { ChevronDown, ChevronRight, FolderPlus, Pencil, Trash2, Users } from "lucide-react";
import { useEffect, useState } from "react";
import { FormDialog } from "../form-dialog";
import { apiEnvelope, readSession } from "../session";

export type Department = {
  id: string;
  name: string;
  parent_id: string | null;
  kind?: "department" | "project";
  path?: string;
  depth?: number;
  description: string;
  member_count: number;
};
type Person = { user_id: string; nickname: string; email: string; department_id: string | null };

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

export function DepartmentDirectory({
  items,
  loading,
  busy,
  manage,
  view,
  edit,
  create,
  remove,
  assign,
}: {
  items: Department[];
  loading: boolean;
  busy: boolean;
  manage: boolean;
  view: (id: string) => void;
  edit: (item: Department) => void;
  create: (id: string) => void;
  remove: (item: Department) => void;
  assign: (item: Department) => void;
}) {
  const [query, setQuery] = useState("");
  const [collapsed, setCollapsed] = useState<string[]>([]);
  const search = query.trim().toLowerCase();
  const matches = (item: Department) => item.name.toLowerCase().includes(search);
  const childrenByParent = new Map<string, Department[]>();
  for (const item of items) {
    const key = item.parent_id ?? "";
    const list = childrenByParent.get(key) ?? [];
    list.push(item);
    childrenByParent.set(key, list);
  }
  const subtreeMatches = (item: Department): boolean => {
    if (matches(item)) return true;
    const kids = childrenByParent.get(item.id) ?? [];
    return kids.some(subtreeMatches);
  };
  type TreeRow = { item: Department; depth: number; expandable: boolean; expanded: boolean };
  const rows: TreeRow[] = [];
  const walk = (parentId: string, depth: number, forceShow: boolean) => {
    const list = childrenByParent.get(parentId) ?? [];
    for (const item of list) {
      const show = forceShow || !search || subtreeMatches(item);
      if (!show) continue;
      const kids = childrenByParent.get(item.id) ?? [];
      const expandable = kids.length > 0;
      const expanded = !!search || !collapsed.includes(item.id);
      rows.push({ item, depth, expandable, expanded });
      if (expandable && expanded) {
        walk(item.id, depth + 1, forceShow || matches(item));
      }
    }
  };
  walk("", 1, false);

  return (
    <>
      <div className="flex flex-wrap items-center gap-3 text-sm text-text-secondary">
        <Input
          className="max-w-xs"
          placeholder="搜索部门"
          aria-label="搜索部门"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
        <span>共 {items.length} 个部门 · 上级人数包含子部门</span>
      </div>
      <div className="team-table-scroll rounded-lg border border-border-default bg-bg-base">
        <table className="team-departments-table w-full table-fixed text-left text-sm">
          <thead className="border-b border-border-default bg-bg-card text-text-secondary">
            <tr>
              <th className="px-4 py-3">部门名称</th>
              <th className="w-28 px-4 py-3">成员数</th>
              {manage && <th className="w-44 px-4 py-3 text-right">操作</th>}
            </tr>
          </thead>
          <tbody className="divide-y divide-border-default">
            {rows.map(({ item, depth, expandable, expanded }) => (
              <tr key={item.id}>
                <th className="px-4 py-3" scope="row">
                  <div
                    className="flex items-center"
                    style={{ paddingLeft: `${(depth - 1) * 24 + (expandable ? 0 : 22)}px` }}
                  >
                    {expandable && (
                      <button
                        className="workspace-row-action shrink-0"
                        aria-label={item.name}
                        aria-expanded={expanded}
                        disabled={!!search}
                        onClick={() =>
                          setCollapsed(
                            expanded
                              ? [...collapsed, item.id]
                              : collapsed.filter((id) => id !== item.id),
                          )
                        }
                      >
                        {expanded ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
                      </button>
                    )}
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5 min-w-0">
                        <span className="truncate" title={item.name}>
                          {item.name}
                        </span>
                        {item.kind === "project" && (
                          <span className="shrink-0 rounded border border-border-default bg-bg-card px-1.5 py-0.5 text-xs font-normal text-text-secondary">
                            项目组
                          </span>
                        )}
                      </div>
                      {item.description && (
                        <div
                          className="truncate text-xs font-normal text-text-secondary"
                          title={item.description}
                        >
                          {item.description}
                        </div>
                      )}
                    </div>
                  </div>
                </th>
                <td className="px-4 py-3">
                  <button
                    className="hover:underline"
                    aria-label={"查看 " + item.name + " 成员"}
                    onClick={() => view(item.id)}
                  >
                    {item.member_count} 人
                  </button>
                </td>
                {manage && (
                  <td className="px-4 py-3">
                    <div className="flex justify-end gap-1">
                      {(item.depth ?? depth) < 8 && (
                        <button
                          className="workspace-row-action"
                          aria-label="创建子部门"
                          title="创建子部门"
                          disabled={busy}
                          onClick={() => {
                            setCollapsed(collapsed.filter((id) => id !== item.id));
                            create(item.id);
                          }}
                        >
                          <FolderPlus size={15} />
                        </button>
                      )}
                      <button
                        className="workspace-row-action"
                        aria-label="管理成员"
                        title="管理成员"
                        disabled={busy}
                        onClick={() => assign(item)}
                      >
                        <Users size={15} />
                      </button>
                      <button
                        className="workspace-row-action"
                        aria-label="修改或移动部门"
                        title="修改或移动部门"
                        disabled={busy}
                        onClick={() => edit(item)}
                      >
                        <Pencil size={15} />
                      </button>
                      <button
                        className="workspace-row-action"
                        aria-label="删除部门"
                        title={
                          expandable
                            ? "请先移动或删除子部门"
                            : item.member_count
                              ? "请先转移成员"
                              : "删除部门"
                        }
                        disabled={busy || expandable || item.member_count > 0}
                        onClick={() => remove(item)}
                      >
                        <Trash2 size={15} />
                      </button>
                    </div>
                  </td>
                )}
              </tr>
            ))}
            {!rows.length && (
              <tr>
                <td colSpan={manage ? 3 : 2} className="p-6 text-center text-text-secondary">
                  {loading
                    ? "正在加载部门…"
                    : search
                      ? "未找到匹配的部门"
                      : manage
                        ? "暂无部门，点击「新建部门」创建第一个部门。"
                        : "暂无部门"}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </>
  );
}

export function DepartmentMembers({
  teamPath,
  target,
  items,
  busy,
  error,
  close,
  save,
}: {
  teamPath: string;
  target: Department;
  items: Department[];
  busy: boolean;
  error: string;
  close: () => void;
  save: (add: string[], remove: string[]) => void;
}) {
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(1);
  const [people, setPeople] = useState<Person[]>([]);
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
    apiEnvelope<Person[]>(teamPath + "/users?" + params, { signal: request.signal }, readSession())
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
      title={"管理成员 · " + target.name}
      submitLabel="保存"
      busy={busy}
      container={window.parent.document.body}
      submitDisabled={!ids.length || ids.length > 100}
      error={ids.length > 100 ? "一次最多调整 100 位成员" : error}
      onDismiss={close}
      onSubmit={(event) => {
        event.preventDefault();
        save(
          ids.filter((id) => changes[id]),
          ids.filter((id) => !changes[id]),
        );
      }}
    >
      <p>仅勾选直属成员。勾选将调入本部门，取消勾选将变为未分配。</p>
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
            const assigned = person.department_id === target.id;
            const id = person.user_id;
            return (
              <label key={id}>
                <input
                  type="checkbox"
                  disabled={busy}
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
                  {items.find((item) => item.id === person.department_id)?.name || "未分配"}
                </span>
              </label>
            );
          })}
      </div>
      <div className="department-pages">
        <span>已调整 {ids.length} 人</span>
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
