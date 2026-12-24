import { useEffect, useState, type MouseEvent } from "react";
import type { DatasetPermission, DatasetRow } from "./datasets-api";
import { api, readSession } from "./session";
import { Check } from "lucide-react";
import { useDialogDropdown } from "./settings/use-dialog-dropdown";
import {
  DepartmentTrigger,
  DepartmentOptions,
  departmentPath,
  type Department,
} from "./department-field";
function sharingOptions(departments: Department[]) {
  const all = new Map(departments.map((item) => [item.id, item]));
  const visible = new Set<string>();
  const parents = new Set<string>();
  for (const item of departments) {
    if (!item.mine) continue;
    visible.add(item.id);
    if (item.parent_id) parents.add(item.parent_id);
    departmentPath(all, item, visible);
  }
  return new Map(
    departments
      .filter((item) => visible.has(item.id))
      .map((item) => [item.id, { ...item, shareable: !!item.mine || parents.has(item.id) }]),
  );
}

export function visibilityChanges(
  original: Pick<DatasetRow, "permission" | "department_ids">,
  scope?: string,
  ids: string[] = [],
) {
  if (scope !== "me" && scope !== "department" && scope !== "team") return {};
  const departments = scope === "department" ? ids : [];
  const saved = original.department_ids ?? [];
  if (
    scope === original.permission &&
    (scope !== "department" ||
      (saved.length === departments.length && departments.every((id) => saved.includes(id))))
  )
    return {};
  return { permission: scope as DatasetPermission, department_ids: departments };
}

const VisibilityLabels = { me: "个人", department: "部门共享", team: "企业共享" };

export function DatasetVisibility({
  scope,
  selected,
  dataset,
  onChange,
  onDepartments,
  disabled,
  horizontal = false,
}: {
  scope?: string;
  selected: string[];
  dataset?: Pick<DatasetRow, "department_ids" | "department_names">;
  onChange: (value: DatasetPermission) => void;
  onDepartments: (ids: string[]) => void;
  disabled: boolean;
  horizontal?: boolean;
}) {
  const { id, trigger, panel, close } = useDialogDropdown();
  const [departments, setDepartments] = useState<Department[]>([]);
  const [failed, setFailed] = useState(false);
  const token = readSession();
  const workspace = sessionStorage.getItem("ragflow.activeWorkspace");
  useEffect(() => {
    if (!workspace || !token) return;
    const controller = new AbortController();
    api<{ departments: Department[] }>(
      "/api/v1/tenants/" + encodeURIComponent(workspace) + "/departments",
      { signal: controller.signal },
      token,
    )
      .then((result) => {
        if (!controller.signal.aborted) setDepartments(result.departments ?? []);
      })
      .catch(() => {
        if (!controller.signal.aborted) setFailed(true);
      });
    return () => controller.abort();
  }, [workspace, token]);
  const choices = sharingOptions(departments);
  const ids = scope === "department" ? selected : [];
  const paths = ids.map((key) => {
    const item = choices.get(key);
    return item
      ? departmentPath(choices, item)
      : dataset?.department_names?.[dataset.department_ids?.indexOf(key) ?? -1] ||
          departments.find((d) => d.id === key)?.name ||
          "已选部门";
  });
  const label =
    scope === "department" || scope === "me" || scope === "team"
      ? VisibilityLabels[scope]
      : "沿用当前设置";
  function toggleDepartment(event: MouseEvent<HTMLButtonElement>) {
    const key = event.currentTarget.value;
    if (disabled) return;
    if (ids.includes(key)) onDepartments(ids.filter((id) => id !== key));
    else if (choices.get(key)?.shareable) onDepartments([...ids, key]);
  }
  function chooseScope(event: MouseEvent<HTMLButtonElement>) {
    const value = event.currentTarget.value;
    if (value !== "department" && value !== "me" && value !== "team") return;
    onChange(value);
    if (value !== "department") close();
  }
  return (
    <div className={horizontal ? "department-field visibility-horizontal" : "department-field"}>
      <label htmlFor={id}>可见范围</label>
      <div className="visibility-control">
        <DepartmentTrigger
          id={id}
          trigger={trigger}
          disabled={disabled}
          selected={ids}
          paths={paths}
          label={label}
          onRemove={toggleDepartment}
        />
        <div ref={panel} className="dataset-visibility" role="group" aria-label="可见范围">
          {Object.entries(VisibilityLabels).map(([key, name]) => (
            <button
              type="button"
              key={key}
              value={key}
              disabled={disabled || (key === "department" && !choices.size)}
              aria-pressed={scope === key}
              onClick={chooseScope}
            >
              <span>{name}</span>
              {scope === key && <Check size={14} aria-hidden="true" />}
            </button>
          ))}
          {scope === "department" && choices.size > 0 && (
            <DepartmentOptions
              byId={choices}
              mode="share"
              selected={ids}
              disabled={disabled}
              choose={toggleDepartment}
            />
          )}
        </div>
        {failed && <span role="alert">部门列表加载失败，请重试</span>}
      </div>
    </div>
  );
}
