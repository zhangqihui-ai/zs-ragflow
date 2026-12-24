import {
  Fragment,
  useState,
  useEffect,
  useRef,
  type MouseEvent,
  type PointerEvent,
  type ReactNode,
  type RefObject,
} from "react";

import { Check, ChevronDown, ChevronRight, X } from "lucide-react";

import { useDialogDropdown } from "./settings/use-dialog-dropdown";

export type Department = {
  id: string;
  name: string;
  parent_id: string | null;
  path?: string;
  depth?: number;
  mine?: boolean;
  shareable?: boolean;
  description: string;
  member_count: number;
};

export function departmentPath(
  byId: ReadonlyMap<string, Department>,
  item: Department,
  ancestors?: Set<string>,
) {
  const names: string[] = [item.name];
  const seen = new Set<string>([item.id]);
  let parentId = item.parent_id;
  while (parentId && !seen.has(parentId)) {
    seen.add(parentId);
    const parent = byId.get(parentId);
    if (!parent) break;
    ancestors?.add(parent.id);
    names.unshift(parent.name);
    parentId = parent.parent_id;
  }
  return names.join(" / ");
}

export function departmentChildren(byId: ReadonlyMap<string, Department>, requireParent = false) {
  const children = new Map<string, Department[]>();
  for (const item of byId.values()) {
    const key = item.parent_id && byId.has(item.parent_id) ? item.parent_id : "";
    if (requireParent && item.parent_id && !key) continue;
    const siblings = children.get(key) ?? [];
    siblings.push(item);
    children.set(key, siblings);
  }
  return children;
}

export function DepartmentTrigger({
  id,
  trigger,
  disabled,
  autoFocus,
  selected,
  paths,
  label,
  primary = false,
  onRemove,
}: {
  id: string;
  trigger: RefObject<HTMLButtonElement>;
  disabled: boolean;
  autoFocus?: boolean;
  selected: string[];
  paths: string[];
  label: string;
  primary?: boolean;
  onRemove?: (event: MouseEvent<HTMLButtonElement>) => void;
}) {
  const tags = !!onRemove && paths.length > 0;
  const title = paths.length ? paths.join("、") : label;
  return (
    <div className="form-field department-trigger">
      <button
        id={id}
        type="button"
        className="department-toggle"
        ref={trigger}
        title={title}
        autoFocus={autoFocus}
        disabled={disabled}
      >
        <ChevronDown size={14} aria-hidden="true" />
      </button>
      {tags ? (
        <div className="visibility-selection">
          {!primary && label}
          {paths.map((path, index) => (
            <small key={selected[index]}>
              {path}
              {primary && index === 0 && <b>主</b>}
              {!disabled && (
                <button
                  type="button"
                  className="department-remove"
                  value={selected[index]}
                  aria-label={"取消选择" + path}
                  title="取消选择"
                  onClick={onRemove}
                >
                  <X size={12} aria-hidden="true" />
                </button>
              )}
            </small>
          ))}
        </div>
      ) : (
        <span>{label}</span>
      )}
    </div>
  );
}

export function DepartmentField({
  label,
  byId,
  disabled,
  mode,
  initial,
}: {
  label: string;
  byId: ReadonlyMap<string, Department>;
  disabled: boolean;
  mode: "assign" | "invite" | "parent";
  initial?: string[];
}) {
  const { id, trigger, panel, close } = useDialogDropdown();
  const multiple = mode !== "parent";
  const parent = mode === "parent";
  const emptyLabel = parent ? "无（一级部门）" : "未分配";
  const [selected, setSelected] = useState(initial ?? []);
  const [changed, setChanged] = useState(false);

  const paths = selected.map((key) => {
    const item = byId.get(key);
    return item ? departmentPath(byId, item) : emptyLabel;
  });

  function choose(event: MouseEvent<HTMLButtonElement>) {
    const key = event.currentTarget.value;
    setChanged(true);
    if (mode === "assign" && key === "unassigned") {
      setSelected([]);
      close();
    } else if (multiple) {
      setSelected((prev) =>
        prev.includes(key) ? prev.filter((item) => item !== key) : [...prev, key],
      );
    } else {
      setSelected([key]);
      close();
    }
  }
  return (
    <div className="department-field">
      <label htmlFor={id}>{label}</label>
      {mode === "assign" && changed && !selected.length && (
        <input type="hidden" name="clearDepartments" value="1" />
      )}
      {selected.map((key) => (
        <input key={key} type="hidden" name={parent ? "parent" : "department"} value={key} />
      ))}
      <DepartmentTrigger
        id={id}
        trigger={trigger}
        disabled={disabled}
        autoFocus={mode === "assign"}
        selected={selected}
        paths={paths}
        label={paths[0] ?? (mode === "assign" && (changed || initial) ? emptyLabel : "选择部门")}
        primary={multiple}
        onRemove={multiple ? choose : undefined}
      />
      <div ref={panel} className="department-options" role="group" aria-label="部门选择">
        <DepartmentOptions
          byId={byId}
          mode={mode}
          selected={selected}
          disabled={disabled}
          choose={choose}
        />
      </div>
    </div>
  );
}

export function DepartmentOptions({
  byId,
  mode,
  selected,
  disabled,
  choose,
}: {
  byId: ReadonlyMap<string, Department>;
  mode: "assign" | "invite" | "parent" | "share";
  selected: string[];
  disabled: boolean;
  choose: (event: MouseEvent<HTMLButtonElement>) => void;
}) {
  const sharing = mode === "share";
  const multiple = mode !== "parent";
  const parent = mode === "parent";
  const emptyLabel = parent ? "无（一级部门）" : "未分配";
  const [branch, setBranch] = useState("");
  const children = departmentChildren(byId, parent);
  const columns = useRef<HTMLDivElement>(null);
  function collapse() {
    setBranch("");
  }
  useEffect(() => {
    const panel = columns.current?.parentElement;
    panel?.addEventListener("beforetoggle", collapse);
    return () => panel?.removeEventListener("beforetoggle", collapse);
  }, []);
  function hover(event: PointerEvent<HTMLDivElement>) {
    if (event.pointerType !== "mouse") return;
    const target = (event.target as HTMLElement).closest("button");
    if (target) setBranch(children.has(target.value) ? target.value : "");
  }
  function expand(event: MouseEvent<HTMLButtonElement>) {
    setBranch(event.currentTarget.value);
  }
  function option(key: string, name: string, depth = 0) {
    if (sharing && !byId.get(key)?.shareable) return null;
    const checked = key === "unassigned" ? !selected.length : selected.includes(key);
    return (
      <button
        key={key}
        type="button"
        value={key}
        disabled={disabled}
        aria-pressed={checked}
        title={name}
        onClick={choose}
      >
        <span style={{ paddingInlineStart: depth * 10 }}>{name}</span>
        {multiple && !sharing && selected[0] === key ? (
          <small>主</small>
        ) : (
          checked && <Check size={14} aria-hidden="true" />
        )}
      </button>
    );
  }
  function groups(key: string, depth = 0): ReactNode {
    return children.get(key)?.map((item) => (
      <Fragment key={item.id}>
        {option(item.id, item.name, depth)}
        {groups(item.id, depth + 1)}
      </Fragment>
    ));
  }
  return (
    <div className="department-columns" ref={columns} onMouseLeave={collapse}>
      <div onPointerMove={hover}>
        {(parent || mode === "assign") && option(parent ? "" : "unassigned", emptyLabel)}
        {children.get("")?.map((item) =>
          !children.has(item.id) ? (
            option(item.id, item.name)
          ) : !sharing || item.shareable ? (
            <div className="department-branch" key={item.id}>
              {option(item.id, item.name)}
              <button
                type="button"
                value={item.id}
                aria-expanded={branch === item.id}
                aria-label={"展开" + item.name}
                onClick={expand}
              >
                <ChevronRight size={14} aria-hidden="true" />
              </button>
            </div>
          ) : (
            <button
              type="button"
              key={item.id}
              value={item.id}
              aria-expanded={branch === item.id}
              title={item.name}
              onClick={expand}
            >
              <span>{item.name}</span>
              <ChevronRight size={14} aria-hidden="true" />
            </button>
          ),
        )}
        {!byId.size && multiple && <span>暂无部门</span>}
      </div>
      {branch && <div key={branch}>{groups(branch)}</div>}
    </div>
  );
}
