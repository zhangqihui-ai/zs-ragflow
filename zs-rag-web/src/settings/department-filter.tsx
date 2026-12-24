import { Fragment, useState, type KeyboardEvent, type MouseEvent, type ReactNode } from "react";
import { Check, ChevronDown } from "lucide-react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuPortal,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { departmentChildren, departmentPath, type Department } from "../department-field";

function filterOption(value: string, onChange: (id: string) => void) {
  return function option(id: string, name: string, depth = 0) {
    function select() {
      onChange(id);
    }
    return (
      <DropdownMenuItem key={id} title={name} onSelect={select}>
        <span className="truncate" style={{ paddingInlineStart: depth * 12 }}>
          {name}
        </span>
        {value === id && <Check aria-hidden="true" />}
      </DropdownMenuItem>
    );
  };
}
function MemberFilter({
  ariaLabel,
  label,
  children,
  open,
  onOpenChange,
}: {
  ariaLabel: string;
  label: string;
  children: ReactNode;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
}) {
  return (
    <DropdownMenu modal={false} open={open} onOpenChange={onOpenChange}>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          aria-label={ariaLabel}
          title={label}
          className="member-filter-trigger"
        >
          <span className="truncate">{label}</span>
          <ChevronDown size={14} className="shrink-0" aria-hidden="true" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="member-filter-menu">
        {children}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
export function MemberChoiceFilter({
  ariaLabel,
  all,
  options,
  value,
  onChange,
}: {
  ariaLabel: string;
  all: string;
  options: Record<string, string>;
  value: string;
  onChange: (value: string) => void;
}) {
  const option = filterOption(value, onChange);
  return (
    <MemberFilter ariaLabel={ariaLabel} label={options[value] ?? all}>
      {option("", all)}
      {Object.entries(options).map(([id, name]) => option(id, name))}
    </MemberFilter>
  );
}
export function DepartmentFilter({
  byId,
  value,
  onChange,
}: {
  byId: ReadonlyMap<string, Department>;
  value: string;
  onChange: (id: string) => void;
}) {
  const [open, setOpen] = useState(false);
  function selectDepartment(event: MouseEvent<HTMLDivElement> | KeyboardEvent<HTMLDivElement>) {
    if ("key" in event && event.key !== "Enter" && event.key !== " ") return;
    // Touch users can tap the chevron to reach groups without hovering.
    if (
      "clientX" in event &&
      "pointerType" in event.nativeEvent &&
      event.nativeEvent.pointerType === "touch" &&
      event.clientX >= event.currentTarget.getBoundingClientRect().right - 32
    )
      return;
    const id = event.currentTarget.dataset.department;
    if (!id) return;
    event.preventDefault();
    setOpen(false);
    onChange(id);
  }
  const selected = byId.get(value);
  const label = selected
    ? departmentPath(byId, selected)
    : value === "unassigned"
      ? "未分配"
      : "全部部门";
  const children = departmentChildren(byId);
  const option = filterOption(value, onChange);
  function groups(id: string, depth = 0): ReactNode {
    return children.get(id)?.map((item) => (
      <Fragment key={item.id}>
        {option(item.id, item.name, depth)}
        {groups(item.id, depth + 1)}
      </Fragment>
    ));
  }
  return (
    <MemberFilter ariaLabel="按部门筛选" label={label} open={open} onOpenChange={setOpen}>
      {option("", "全部部门")}
      {option("unassigned", "未分配")}
      {children.get("")?.map((item) =>
        children.has(item.id) ? (
          <DropdownMenuSub key={item.id}>
            <DropdownMenuSubTrigger
              data-department={item.id}
              onClick={selectDepartment}
              onKeyDown={selectDepartment}
            >
              <span title={item.name} className="truncate">
                {item.name}
              </span>
              {value === item.id && <Check aria-hidden="true" />}
            </DropdownMenuSubTrigger>
            <DropdownMenuPortal>
              <DropdownMenuSubContent className="member-filter-menu">
                {groups(item.id)}
              </DropdownMenuSubContent>
            </DropdownMenuPortal>
          </DropdownMenuSub>
        ) : (
          option(item.id, item.name)
        ),
      )}
    </MemberFilter>
  );
}
