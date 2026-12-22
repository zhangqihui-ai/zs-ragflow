import { CreateButton } from "@/components/create-button";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Archive,
  Ellipsis,
  Network,
  Users,
  Database,
  ArrowUpRight,
  HardDrive,
  LogOut,
  Pencil,
} from "lucide-react";
import {
  useEffect,
  useRef,
  useState,
  type ChangeEvent,
  type FormEvent,
  type MouseEvent,
} from "react";
import { AccountAvatar } from "../account-avatar";
import {
  DepartmentDirectory,
  DepartmentMembers,
  departmentPath,
  type Department,
  RoleLabels,
  type Membership,
} from "./department-directory";
import { WorkspaceAuditPanel } from "./workspace-audit-panel";
import { WorkspaceRolesPanel } from "./workspace-roles-panel";
import { FormDialog } from "../form-dialog";
import { api, apiEnvelope, readSession } from "../session";
import { loadWorkspaces, type Workspace, type WorkspaceTeams } from "../workspace-api";

const TenantEndpoint = "/api/v1/tenants";
const PageSize = 20;
const BytesPerGB = 1_000_000_000;
const FormatNumber = new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 2 });
const FormatDate = new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium" });
const StatusLabels: Record<string, string> = { "1": "已加入", "2": "待接受", "4": "待审核" };
const SelectStyle =
  "h-9 max-w-full truncate rounded-md border border-border-default bg-bg-base px-3 text-sm";
const TeamTabs = [
  { id: "teams", label: "企业概览" },
  { id: "members", label: "成员" },
  { id: "departments", label: "部门" },
  { id: "roles", label: "角色权限" },
  { id: "audit", label: "审计日志" },
] as const;
const InputDialogs = {
  renameTeam: { title: "修改空间信息", field: "企业空间名称", submit: "保存" },
  quota: { title: "调整知识库存储配额", submit: "保存" },
  archive: { title: "归档企业空间", submit: "确认归档" },
  leave: { title: "退出空间", submit: "确认退出" },
  ownerLeave: { title: "退出空间前请转让所有权", submit: "前往成员管理" },
  createDepartment: { title: "新建部门", field: "部门名称", submit: "创建" },
  renameDepartment: { title: "修改或移动部门", field: "部门名称", submit: "保存" },
  changeRole: { title: "修改角色", submit: "保存" },
  invite: { title: "添加成员", field: "成员邮箱", submit: "确认添加" },
  assign: { title: "分配部门", submit: "确认分配" },
} as const;

type DepartmentData = { departments: Department[]; member_count: number };
type LeaveDetails = {
  user_id: string;
  private_dataset_count: number;
  recipients: Pick<Membership, "user_id" | "nickname" | "email">[];
};
type TeamTab = (typeof TeamTabs)[number]["id"];
type FormMode =
  | { kind: "invite" | "assign" | "createDepartment"; parentID?: string }
  | { kind: "renameTeam" | "quota" | "archive" | "ownerLeave"; team: Workspace }
  | { kind: "leave"; team: Workspace; details: LeaveDetails; removing?: string }
  | { kind: "changeRole"; member: Membership }
  | { kind: "renameDepartment"; department: Department };

function RoleField({
  owner,
  initial = "normal",
  busy,
}: {
  owner: boolean;
  initial?: string;
  busy: boolean;
}) {
  const [role, setRole] = useState(initial);
  return (
    <label>
      角色
      <select
        name="role"
        value={role}
        onChange={(event) => setRole(event.target.value)}
        disabled={busy}
        required
      >
        {owner && <option value="admin">{RoleLabels.admin}</option>}
        <option value="normal">{RoleLabels.normal}</option>
        <option value="viewer">{RoleLabels.viewer}</option>
      </select>
      <small>
        {role === "admin"
          ? "管理空间、成员、模型及共享资源。"
          : role === "viewer"
            ? "可查看资源、问答、搜索和使用智能体，不能上传、下载或修改资源。"
            : "可创建和编辑资源，不能管理空间、模型或 MCP。"}
      </small>
    </label>
  );
}

function canManageTeam(team?: Workspace) {
  return team?.role === "owner" || team?.role === "admin";
}

function WorkspaceStorage({ workspace }: { workspace: Workspace }) {
  if (workspace.storage_used_bytes == null || !workspace.storage_quota_bytes) return <span>—</span>;
  const used = workspace.storage_used_bytes;
  const quota = workspace.storage_quota_bytes;
  const percent = (used / quota) * 100;
  const amount =
    used > 0 && used < 10_000_000
      ? `${FormatNumber.format(used / 1_000_000)} MB`
      : `${FormatNumber.format(used / BytesPerGB)} GB`;
  return (
    <div
      className="workspace-storage"
      data-usage={
        percent >= 100 ? "full" : percent >= 90 ? "high" : percent >= 80 ? "near" : "normal"
      }
    >
      <div className="flex flex-wrap justify-between gap-x-1 text-xs">
        <span>
          {amount} / {FormatNumber.format(quota / BytesPerGB)} GB
        </span>
        <strong>
          {percent < 100 && percent >= 99.99 ? "99.99" : FormatNumber.format(percent)}%
          {used >= quota && " · 已满"}
        </strong>
      </div>
      <progress
        max={quota}
        value={Math.min(used, quota)}
        aria-label="知识库存储使用率"
        title={`${used} / ${quota} 字节`}
      />
    </div>
  );
}

function workspaceRequest<T>(path: string, method: string, body?: object) {
  return api<T>(path, { method, body: body && JSON.stringify(body) }, readSession());
}

export default function EnterpriseWorkspaces() {
  const [workspace, setWorkspace] = useState<WorkspaceTeams>();
  const [directory, setDirectory] = useState<DepartmentData>();
  const [members, setMembers] = useState<Membership[]>([]);
  const [total, setTotal] = useState(0);
  const [requestedTab, setTab] = useState<TeamTab>(() => {
    const tab = new URLSearchParams(window.parent.location.search).get("tab");
    return TeamTabs.find(({ id }) => id === tab)?.id ?? "teams";
  });
  const [keywords, setKeywords] = useState("");
  const [role, setRole] = useState("");
  const [status, setStatus] = useState("");
  const [managed, setManaged] = useState<{ department: Department; addOnly: boolean }>();
  const [department, setDepartment] = useState("");
  const [page, setPage] = useState(1);
  const [selected, setSelected] = useState<string[]>([]);
  const [form, setForm] = useState<FormMode>();
  const [revision, setRevision] = useState(0);
  const [loading, setLoading] = useState(true);
  const [loadingMembers, setLoadingMembers] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [formError, setFormError] = useState("");
  const pending = useRef(false);

  const inputDialog = form && InputDialogs[form.kind];
  const archiveBlocked =
    form?.kind === "archive" &&
    ((form.team.dataset_count ?? 0) > 0 || formError.includes("全部知识库"));

  const current = workspace?.teams.find(({ id }) => id === workspace.current_id);
  const hasDepartments = current?.workspace_type === "enterprise";
  const canManage = canManageTeam(current);
  const visibleTabs = TeamTabs.filter(({ id }) => {
    if (id === "departments" || id === "roles") return hasDepartments;
    if (id === "audit") return hasDepartments && canManage;
    return true;
  });
  const tab = !current
    ? "teams"
    : (visibleTabs.find(({ id }) => id === requestedTab)?.id ?? "members");
  const currentName =
    form?.kind === "renameDepartment"
      ? form.department.name
      : form?.kind === "renameTeam"
        ? form.team.name
        : undefined;
  const teamID = current?.id;

  const teamPath = TenantEndpoint + "/" + encodeURIComponent(teamID ?? "");
  const departments = directory?.departments ?? [];
  const pageCount = Math.max(1, Math.ceil(total / PageSize));

  function showError(reason: unknown) {
    setError(reason instanceof Error ? reason.message : "操作失败，请重试。");
  }

  useEffect(() => {
    const request = new AbortController();
    loadWorkspaces(request.signal)
      .then((selection) => {
        setWorkspace(selection);
      })
      .catch((reason) => {
        if (!request.signal.aborted) showError(reason);
      })
      .finally(() => {
        if (!request.signal.aborted) setLoading(false);
      });
    return () => request.abort();
  }, [revision]);

  useEffect(() => {
    if (!teamID || !hasDepartments) return;
    const request = new AbortController();
    api<DepartmentData>(teamPath + "/departments", { signal: request.signal }, readSession())
      .then(setDirectory)
      .catch((reason) => {
        if (!request.signal.aborted) showError(reason);
      });
    return () => request.abort();
  }, [hasDepartments, teamID, teamPath, revision]);

  useEffect(() => {
    if (!teamID || tab !== "members") return;
    const request = new AbortController();
    const query = new URLSearchParams({ page: String(page), page_size: String(PageSize) });
    if (role) query.set("role", role);
    if (status && canManage) query.set("status", status);
    if (keywords.trim()) query.set("keywords", keywords.trim());
    if (hasDepartments && department) query.set("department_id", department);
    setLoadingMembers(true);
    apiEnvelope<Membership[]>(
      teamPath + "/users?" + query,
      { signal: request.signal },
      readSession(),
    )
      .then((result) => {
        const matching = result.total ?? result.data.length;
        const lastPage = Math.max(1, Math.ceil(matching / PageSize));
        if (page > lastPage) {
          setPage(lastPage);
          return;
        }
        setMembers(result.data);
        setTotal(matching);
      })
      .catch((reason) => {
        if (!request.signal.aborted) {
          setMembers([]);
          setTotal(0);
          showError(reason);
        }
      })
      .finally(() => {
        if (!request.signal.aborted) setLoadingMembers(false);
      });
    return () => request.abort();
  }, [
    teamID,
    teamPath,
    tab,
    hasDepartments,
    department,
    keywords,
    role,
    status,
    canManage,
    page,
    revision,
  ]);

  async function submit(action: () => Promise<unknown>, reportError = showError) {
    if (pending.current) return;
    pending.current = true;
    setBusy(true);
    setError("");
    try {
      await action();
      setForm(undefined);
      setSelected([]);
      setRevision((previous) => previous + 1);
    } catch (reason) {
      reportError(reason);
    } finally {
      pending.current = false;
      setBusy(false);
    }
  }

  function showTab(next: TeamTab) {
    const host = window.parent;
    const url = new URL(host.location.href);
    if (next === "teams") url.searchParams.delete("tab");
    else url.searchParams.set("tab", next);
    host.history.replaceState(host.history.state, "", url);
    setTab(next);
    setForm(undefined);
    setSelected([]);
  }

  function showDepartmentMembers(id: string) {
    setDepartment(id);
    setRole("");
    setStatus(canManage ? "1" : "");
    setKeywords("");
    setPage(1);
    showTab("members");
  }

  function changePage(next: number) {
    setPage(next);
    setSelected([]);
    if (form?.kind === "assign") setForm(undefined);
  }

  function handleKeywords(event: ChangeEvent<HTMLInputElement>) {
    setKeywords(event.currentTarget.value);
    changePage(1);
  }

  function handleDepartmentFilter(event: ChangeEvent<HTMLSelectElement>) {
    setDepartment(event.currentTarget.value);
    changePage(1);
  }

  function previousPage() {
    changePage(page - 1);
  }

  function nextPage() {
    changePage(page + 1);
  }

  function handleSelection(event: ChangeEvent<HTMLInputElement>) {
    const { checked, value } = event.currentTarget;
    setSelected((previous) =>
      checked ? [...previous, value] : previous.filter((id) => id !== value),
    );
  }

  function openForm(event: MouseEvent<HTMLButtonElement>) {
    const kind = event.currentTarget.value as FormMode["kind"];
    if (kind === "invite" || kind === "assign" || kind === "createDepartment") {
      setFormError("");
      setForm({ kind });
    }
  }

  function closeForm() {
    if (pending.current) return;
    setForm(undefined);
    setFormError("");
  }

  function showFormError(reason: unknown) {
    setFormError(reason instanceof Error ? reason.message : "操作失败，请重试。");
  }

  function handleForm(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!form) return;
    const data = new FormData(event.currentTarget);
    const name = String(data.get("name") ?? "").trim();
    if (data.has("name") && !name) {
      showFormError(new Error("请输入名称。"));
      return;
    }
    setFormError("");
    const description = String(data.get("description") ?? "").trim();
    void submit(async () => {
      switch (form.kind) {
        case "renameTeam":
          await workspaceRequest(
            TenantEndpoint + "/" + encodeURIComponent(form.team.id) + "/workspace",
            "PATCH",
            form.team.workspace_type === "enterprise" ? { name, description } : { description },
          );
          window.parent.location.reload();
          break;
        case "quota": {
          const quota = Number(data.get("quota")) * BytesPerGB;
          const bytes = Math.round(quota);
          if (!Number.isSafeInteger(bytes) || bytes <= 0) throw new Error("请输入有效的存储配额。");
          await workspaceRequest(
            TenantEndpoint + "/" + encodeURIComponent(form.team.id) + "/storage-quota",
            "PATCH",
            { storage_quota_bytes: bytes },
          );
          break;
        }
        case "archive":
          await workspaceRequest(
            TenantEndpoint + "/" + encodeURIComponent(form.team.id) + "/workspace",
            "DELETE",
          );
          window.parent.location.reload();
          break;
        case "ownerLeave":
          showDepartmentMembers("");
          break;
        case "leave": {
          const recipient = data.get("recipient");
          await workspaceRequest(
            TenantEndpoint + "/" + encodeURIComponent(form.team.id) + "/users",
            "DELETE",
            {
              user_id: form.details.user_id,
              recipient_user_id: typeof recipient === "string" ? recipient : undefined,
            },
          );
          if (form.team.id === teamID && !form.removing) {
            sessionStorage.removeItem("ragflow.activeWorkspace");
            sessionStorage.removeItem("ragflow.activeWorkspaceType");
          }
          window.parent.location.reload();
          break;
        }
        case "changeRole":
          await workspaceRequest(
            teamPath + "/users/" + encodeURIComponent(form.member.user_id),
            "PATCH",
            { role: data.get("role") },
          );
          break;
        case "invite":
          await workspaceRequest(teamPath + "/members", "POST", {
            role: data.get("role"),
            email: String(data.get("email")).trim(),
            department_ids: data.getAll("department"),
          });
          break;
        case "createDepartment":
        case "renameDepartment": {
          const editing = form.kind === "renameDepartment";
          const suffix = editing ? "/" + encodeURIComponent(form.department.id) : "";
          await workspaceRequest(teamPath + "/departments" + suffix, editing ? "PATCH" : "POST", {
            name,
            description,
            parent_id: data.get("parent") ?? "",
          });
          break;
        }
        case "assign":
          await workspaceRequest(teamPath + "/departments/assignment", "PATCH", {
            department_id:
              data.get("department") === "unassigned" ? null : String(data.get("department")),
            user_ids: selected,
          });
          break;
      }
    }, showFormError);
  }

  async function openLeaveDialog() {
    const team = current;
    if (!team || pending.current) return;
    if (team.role === "owner") {
      if (team.workspace_type === "enterprise") {
        setFormError("");
        setForm({ kind: "ownerLeave", team });
      }
      return;
    }
    pending.current = true;
    setBusy(true);
    setError("");
    try {
      const details = await api<LeaveDetails>(
        TenantEndpoint + "/" + encodeURIComponent(team.id) + "/leave",
        {},
        readSession(),
      );
      setFormError("");
      setForm({ kind: "leave", team, details });
    } catch (reason) {
      showError(reason);
    } finally {
      pending.current = false;
      setBusy(false);
    }
  }

  function openWorkspaceDatasets() {
    window.parent.location.assign("/datasets");
  }
  function openTeamForm(kind: "renameTeam" | "quota" | "archive") {
    if (current) {
      setFormError("");
      setForm({ kind, team: current });
    }
  }
  function handleMemberAction(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const id = String(data.get("member"));
    const action = (event.nativeEvent as SubmitEvent).submitter?.getAttribute("value");
    if (!action) return;
    if (action === "assign") {
      setSelected([id]);
      setFormError("");
      setForm({ kind: "assign" });
      return;
    }
    if (action === "changeRole") {
      const member = members.find((item) => item.user_id === id);
      if (member) {
        setFormError("");
        setForm({ kind: "changeRole", member });
      }
      return;
    }
    if (action === "owner" && !window.confirm("确定将企业空间所有权转让给此成员？")) return;
    if (action === "remove") {
      const member = members.find((item) => item.user_id === id);
      if (member?.status === "1" && current) {
        if (pending.current) return;
        pending.current = true;
        setBusy(true);
        void (async () => {
          const details = await api<LeaveDetails>(
            teamPath + "/members/" + encodeURIComponent(id) + "/leave",
            {},
            readSession(),
          );
          setFormError("");
          setForm({
            kind: "leave",
            team: current,
            details,
            removing: member.nickname || member.email,
          });
        })()
          .catch(showError)
          .finally(() => {
            pending.current = false;
            setBusy(false);
          });
        return;
      }
      const verb =
        member?.status === "2" ? "撤销邀请" : member?.status === "4" ? "拒绝申请" : "移除成员";
      if (!window.confirm("确定" + verb + "「" + (member?.nickname || member?.email) + "」？"))
        return;
    }
    void submit(() =>
      action === "remove"
        ? workspaceRequest(teamPath + "/users", "DELETE", { user_id: id })
        : workspaceRequest(teamPath + "/users/" + encodeURIComponent(id), "PATCH", {
            role: action,
          }),
    );
  }

  function removeDepartment({ id, name }: Department) {
    if (window.confirm("确定删除空部门「" + name + "」？")) {
      void submit(async () => {
        await workspaceRequest(teamPath + "/departments/" + encodeURIComponent(id), "DELETE");
        if (department === id) setDepartment("");
      });
    }
  }

  return (
    <section className="team-management min-w-0 text-text-primary" aria-label="企业空间">
      <div className="space-y-4 px-4 pb-4">
        {error && (
          <p
            role="alert"
            className="break-words rounded border border-border-default bg-bg-base p-3"
          >
            {error}
          </p>
        )}

        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border-default">
          <nav className="flex gap-4" aria-label="企业空间视图">
            {visibleTabs.map(({ id, label }) => (
              <button
                key={id}
                type="button"
                onClick={() => showTab(id)}
                aria-current={tab === id ? "page" : undefined}
                disabled={busy || (id !== "teams" && !current)}
                className={
                  tab === id
                    ? "border-b-2 border-nav-active-text px-3 py-2 font-medium text-nav-active-text"
                    : "px-3 py-2 text-text-secondary disabled:opacity-50"
                }
              >
                {label}
              </button>
            ))}
          </nav>
          {canManage && (tab === "members" || tab === "departments") && (
            <CreateButton
              type="button"
              value={tab === "members" ? "invite" : "createDepartment"}
              disabled={busy}
              className="mb-2"
              onClick={openForm}
            >
              {tab === "members" ? "添加成员" : "新建部门"}
            </CreateButton>
          )}
        </div>
        {managed && (
          <DepartmentMembers
            teamPath={teamPath}
            items={departments}
            target={managed.department}
            addOnly={managed.addOnly}
            busy={busy}
            error={formError}
            close={() => setManaged(undefined)}
            save={(add, remove) =>
              void submit(async () => {
                await workspaceRequest(teamPath + "/departments/assignment", "PATCH", {
                  department_id: managed.department.id,
                  user_ids: add,
                  remove_user_ids: remove,
                });
                setManaged(undefined);
              }, showFormError)
            }
          />
        )}
        {form && inputDialog && (
          <FormDialog
            key={form.kind}
            title={
              form.kind === "leave" && form.removing
                ? "移除成员"
                : form.kind === "createDepartment" && form.parentID
                  ? "创建子部门"
                  : inputDialog.title
            }
            submitLabel={
              form.kind === "leave" && form.removing
                ? form.details.private_dataset_count
                  ? "转交并移除"
                  : "确认移除"
                : form.kind === "leave" && form.details.private_dataset_count > 0
                  ? "转交并退出"
                  : inputDialog.submit
            }
            busy={busy}
            submitDisabled={
              archiveBlocked ||
              (form.kind === "assign" && !selected.length) ||
              (form.kind === "leave" &&
                form.details.private_dataset_count > 0 &&
                !form.details.recipients.length)
            }
            danger={form.kind === "archive"}
            error={formError}
            onSubmit={handleForm}
            onDismiss={closeForm}
            container={window.parent.document.body}
          >
            {form.kind === "quota" ? (
              <>
                <p>{form.team.name}</p>
                <WorkspaceStorage workspace={form.team} />
                <label>
                  存储配额（GB）
                  <input
                    name="quota"
                    type="number"
                    min="0.000000001"
                    step="0.000000001"
                    required
                    autoFocus
                    disabled={busy}
                    defaultValue={(form.team.storage_quota_bytes ?? 10 * BytesPerGB) / BytesPerGB}
                  />
                </label>
              </>
            ) : form.kind === "archive" ? (
              archiveBlocked ? (
                <>
                  <p>
                    请先删除「{form.team.name}」内的全部知识库，再归档。个人知识库由创建者清理。
                  </p>
                  <button
                    className="button"
                    type="button"
                    disabled={busy}
                    onClick={openWorkspaceDatasets}
                  >
                    前往知识库
                  </button>
                </>
              ) : (
                <p>归档「{form.team.name}」后，成员将无法进入该空间。模型、聊天等资源会保留。</p>
              )
            ) : form.kind === "ownerLeave" ? (
              <p className="break-words">
                你是「{form.team.name}
                」的所有者。请在成员管理中把所有权转让给另一位正式成员，之后即可退出。若还没有其他成员，请先添加一位成员加入。
              </p>
            ) : form.kind === "leave" ? (
              form.details.private_dataset_count > 0 ? (
                <>
                  <p className="break-words">
                    {form.removing || "你"}在「{form.team.name}」中有{" "}
                    {form.details.private_dataset_count}{" "}
                    个个人知识库。请将它们转交给一位空间成员。转交后仍为个人可见。
                  </p>
                  {form.details.recipients.length > 0 ? (
                    <label>
                      接收成员
                      <select
                        name="recipient"
                        className="max-w-full truncate"
                        defaultValue=""
                        required
                        autoFocus
                        disabled={busy}
                      >
                        <option value="" disabled>
                          选择空间成员
                        </option>
                        {form.details.recipients.map((member) => (
                          <option key={member.user_id} value={member.user_id}>
                            {member.nickname
                              ? `${member.nickname} (${member.email})`
                              : member.email}
                          </option>
                        ))}
                      </select>
                    </label>
                  ) : (
                    <p>当前没有可以接收个人知识库的成员。</p>
                  )}
                </>
              ) : (
                <p className="break-words">
                  {form.removing
                    ? "确认移除成员 " + form.removing + "？"
                    : "确定退出「" + form.team.name + "」？退出后将无法访问该企业。"}
                </p>
              )
            ) : "field" in inputDialog &&
              !(form.kind === "renameTeam" && form.team.workspace_type === "personal") ? (
              <label>
                {inputDialog.field}
                {form.kind === "invite" ? (
                  <input
                    name="email"
                    type="email"
                    placeholder="输入已注册账号的邮箱"
                    required
                    autoFocus
                    disabled={busy}
                  />
                ) : (
                  <input
                    name="name"
                    defaultValue={currentName}
                    placeholder={"输入" + inputDialog.field}
                    required
                    autoFocus
                    maxLength={128}
                    disabled={busy}
                  />
                )}
              </label>
            ) : (
              form.kind === "assign" && (
                <label>
                  为 {selected.length} 位成员分配部门
                  <select name="department" defaultValue="" required autoFocus disabled={busy}>
                    <option value="" disabled>
                      选择部门
                    </option>
                    <option value="unassigned">未分配</option>
                    {departments.map((item) => (
                      <option key={item.id} value={item.id}>
                        {departmentPath(departments, item)}
                      </option>
                    ))}
                  </select>
                </label>
              )
            )}
            {form.kind === "changeRole" && (
              <p>
                {form.member.nickname}（{form.member.email}）
              </p>
            )}
            {(form.kind === "invite" || form.kind === "changeRole") && (
              <RoleField
                owner={current?.role === "owner"}
                initial={form.kind === "changeRole" ? form.member.role : undefined}
                busy={busy}
              />
            )}
            {form.kind === "invite" && hasDepartments && (
              <label>
                所属部门（可多选，首项为主部门）
                <select multiple name="department" defaultValue={[]} disabled={busy}>
                  {departments.map((item) => (
                    <option key={item.id} value={item.id}>
                      {departmentPath(departments, item)}
                    </option>
                  ))}
                </select>
              </label>
            )}
            {(form.kind === "createDepartment" || form.kind === "renameDepartment") && (
              <>
                <label>
                  上级部门（最多 8 级）
                  <select
                    name="parent"
                    defaultValue={
                      form.kind === "renameDepartment"
                        ? form.department.parent_id || ""
                        : form.parentID || ""
                    }
                    disabled={busy}
                  >
                    <option value="">无（一级部门）</option>
                    {departments
                      .filter(
                        (item) =>
                          (item.depth ?? 1) < 8 &&
                          (form.kind !== "renameDepartment" ||
                            (item.id !== form.department.id &&
                              !(
                                form.department.path &&
                                item.path &&
                                item.path.startsWith(form.department.path)
                              ))),
                      )
                      .map((item) => (
                        <option key={item.id} value={item.id}>
                          {departmentPath(departments, item)}
                        </option>
                      ))}
                  </select>
                </label>
                <label>
                  部门描述
                  <textarea
                    name="description"
                    rows={3}
                    maxLength={512}
                    disabled={busy}
                    defaultValue={
                      form.kind === "renameDepartment" ? form.department.description : ""
                    }
                  />
                </label>
              </>
            )}
            {form.kind === "renameTeam" && (
              <label>
                空间描述
                <textarea
                  name="description"
                  rows={3}
                  maxLength={512}
                  disabled={busy}
                  autoFocus={form.team.workspace_type === "personal"}
                  defaultValue={form.team.description}
                />
              </label>
            )}
          </FormDialog>
        )}

        {tab === "teams" &&
          (!current ? (
            <p className="text-sm text-text-secondary">
              {loading ? "正在加载企业空间…" : "请在右上角选择或创建企业空间。"}
            </p>
          ) : (
            <div className="enterprise-overview">
              <section className="overview-card">
                <div className="overview-heading">
                  <span className="enterprise-initial" aria-hidden="true">
                    {Array.from(current.name.trim())[0]}
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <h2 className="truncate text-lg font-semibold" title={current.name}>
                        {current.name}
                      </h2>
                      <span
                        className="member-role rounded-md px-2 py-0.5 text-xs font-medium"
                        data-role={current.role}
                        title="我的角色"
                      >
                        {RoleLabels[current.role] ?? "—"}
                      </span>
                    </div>
                    <p className="mt-1 text-xs text-text-secondary">
                      创建于 {current.create_time ? FormatDate.format(current.create_time) : "—"}
                    </p>
                  </div>
                  {canManage && (
                    <Button
                      variant="outline"
                      disabled={busy}
                      onClick={() => openTeamForm("renameTeam")}
                    >
                      <Pencil size={14} />
                      修改信息
                    </Button>
                  )}
                </div>
                {current.description && (
                  <p className="overview-description">{current.description}</p>
                )}
                <div className="overview-stats">
                  <button disabled={busy} onClick={() => showDepartmentMembers("")}>
                    <span>
                      <Users size={16} />
                      企业成员
                      <ArrowUpRight size={14} />
                    </span>
                    <strong>{current.member_count ?? directory?.member_count ?? "—"}</strong> 人
                  </button>
                  {hasDepartments && (
                    <button disabled={busy} onClick={() => showTab("departments")}>
                      <span>
                        <Network size={16} />
                        部门数量
                        <ArrowUpRight size={14} />
                      </span>
                      <strong>{directory?.departments.length ?? "—"}</strong> 个
                    </button>
                  )}
                  <button disabled={busy} onClick={openWorkspaceDatasets}>
                    <span>
                      <Database size={16} />
                      知识库
                      <ArrowUpRight size={14} />
                    </span>
                    <strong>{current.dataset_count ?? "—"}</strong> 个
                  </button>
                </div>
              </section>
              <section className="overview-card">
                <div className="overview-heading">
                  <h3>
                    <HardDrive size={16} />
                    知识库存储
                  </h3>
                  {canManage && workspace?.platform_admin && (
                    <Button variant="outline" disabled={busy} onClick={() => openTeamForm("quota")}>
                      调整存储配额
                    </Button>
                  )}
                </div>
                <WorkspaceStorage workspace={current} />
              </section>
              {(hasDepartments || current.role !== "owner") && (
                <section className="overview-card overview-heading">
                  <h3>企业管理</h3>
                  <div className="flex flex-wrap gap-2">
                    {hasDepartments && current.role === "owner" && (
                      <Button
                        variant="outline"
                        disabled={busy}
                        onClick={() => openTeamForm("archive")}
                      >
                        <Archive size={15} />
                        归档企业
                      </Button>
                    )}
                    <Button variant="outline" disabled={busy} onClick={openLeaveDialog}>
                      <LogOut size={15} />
                      退出企业
                    </Button>
                  </div>
                </section>
              )}
            </div>
          ))}
        {current && tab === "members" && (
          <>
            <div className="enterprise-filters">
              {hasDepartments && canManage && selected.length > 0 ? (
                <>
                  <span role="status">已选择 {selected.length} 位成员</span>
                  <Button
                    type="button"
                    variant="outline"
                    value="assign"
                    onClick={openForm}
                    disabled={busy}
                  >
                    分配部门
                  </Button>
                  <button type="button" disabled={busy} onClick={() => setSelected([])}>
                    取消选择
                  </button>
                </>
              ) : (
                <>
                  <Input
                    value={keywords}
                    onChange={handleKeywords}
                    placeholder="搜索姓名或邮箱"
                    aria-label="搜索姓名或邮箱"
                  />
                  {hasDepartments && (
                    <select
                      className={SelectStyle + " w-44"}
                      value={department}
                      onChange={handleDepartmentFilter}
                      aria-label="按部门筛选"
                    >
                      <option value="">全部部门</option>
                      <option value="unassigned">未分配</option>
                      {departments.map((item) => (
                        <option key={item.id} value={item.id}>
                          {departmentPath(departments, item)}
                        </option>
                      ))}
                    </select>
                  )}
                  <select
                    className={SelectStyle}
                    aria-label="按角色筛选"
                    value={role}
                    onChange={(e) => {
                      setRole(e.target.value);
                      changePage(1);
                    }}
                  >
                    <option value="">全部角色</option>
                    {Object.entries(RoleLabels).map(([value, label]) => (
                      <option key={value} value={value}>
                        {label}
                      </option>
                    ))}
                  </select>
                  {canManage && (
                    <select
                      className={SelectStyle}
                      aria-label="按状态筛选"
                      value={status}
                      onChange={(e) => {
                        setStatus(e.target.value);
                        changePage(1);
                      }}
                    >
                      <option value="">全部状态</option>
                      <option value="1">已加入</option>

                      {current.requested_count || status === "4" ? (
                        <option value="4">待审核</option>
                      ) : null}
                    </select>
                  )}
                </>
              )}
              <span className="ml-auto text-sm text-text-secondary">
                正式成员 {current.member_count ?? directory?.member_count ?? "—"} 人
                {canManage &&
                  !!current.requested_count &&
                  " · 待审核 " + current.requested_count + " 人"}
              </span>
            </div>
            <div className="team-table-scroll rounded-lg border border-border-default bg-bg-base">
              <table
                className="team-members-table w-full table-fixed text-left text-sm"
                aria-busy={loadingMembers}
              >
                <thead className="border-b border-border-default bg-bg-card text-text-secondary">
                  <tr>
                    {hasDepartments && canManage && (
                      <th className="w-10 px-3 py-3" scope="col">
                        <span className="sr-only">选择成员</span>
                      </th>
                    )}
                    <th className="team-column-member px-3 py-3" scope="col">
                      成员
                    </th>

                    {hasDepartments && (
                      <th className="team-column-department px-3 py-3" scope="col">
                        部门
                      </th>
                    )}
                    <th className="team-column-role px-3 py-3" scope="col">
                      角色
                    </th>
                    <th className="team-column-status px-3 py-3" scope="col">
                      状态
                    </th>
                    <th className="w-36 px-3 py-3" scope="col">
                      加入时间
                    </th>
                    {canManage && (
                      <th className="w-24 px-3 py-3 text-right" scope="col">
                        操作
                      </th>
                    )}
                  </tr>
                </thead>
                <tbody className="divide-y divide-border-default">
                  {loadingMembers || !members.length ? (
                    <tr>
                      <td
                        colSpan={
                          4 +
                          Number(hasDepartments) +
                          Number(canManage) +
                          Number(hasDepartments && canManage)
                        }
                        className="p-6 text-center text-text-secondary"
                      >
                        {loadingMembers ? "正在加载成员…" : "暂无符合条件的成员"}
                      </td>
                    </tr>
                  ) : (
                    members.map((member) => {
                      const joined = member.status === "1";
                      const memberDepartments = departments.filter(
                        (d) =>
                          member.department_ids?.includes(d.id) || member.department_id === d.id,
                      );
                      const removable =
                        member.role !== "owner" &&
                        (member.role !== "admin" || current.role === "owner");
                      return (
                        <tr key={member.user_id}>
                          {hasDepartments && canManage && (
                            <td className="px-3 py-3">
                              {joined && (
                                <input
                                  type="checkbox"
                                  value={member.user_id}
                                  checked={selected.includes(member.user_id)}
                                  onChange={handleSelection}
                                  aria-label={"选择 " + (member.nickname || member.email)}
                                  disabled={busy}
                                />
                              )}
                            </td>
                          )}
                          <th
                            scope="row"
                            className="truncate px-3 py-3"
                            title={member.nickname || member.email}
                          >
                            <div className="flex items-center gap-2">
                              <AccountAvatar profile={{ ...member, id: member.user_id }} />
                              <div className="min-w-0">
                                <div className="flex items-center gap-2">
                                  <span className="truncate">
                                    {member.nickname || member.email}
                                  </span>
                                  {member.is_self && (
                                    <span className="shrink-0 text-xs font-normal text-text-secondary">
                                      我
                                    </span>
                                  )}
                                </div>
                                {member.nickname && (
                                  <div
                                    className="truncate text-xs font-normal text-text-secondary"
                                    title={member.email}
                                  >
                                    {member.email}
                                  </div>
                                )}
                              </div>
                            </div>
                          </th>
                          {hasDepartments && (
                            <td
                              className="truncate px-3 py-3"
                              title={memberDepartments
                                .map((d) => departmentPath(departments, d))
                                .join("、")}
                            >
                              <div className="enterprise-chips">
                                {memberDepartments.slice(0, 2).map((d) => (
                                  <span className="truncate" key={d.id}>
                                    {d.name}
                                  </span>
                                ))}
                                {memberDepartments.length > 2 && (
                                  <span className="shrink-0">+{memberDepartments.length - 2}</span>
                                )}
                                {!memberDepartments.length && (joined ? "未分配" : "—")}
                              </div>
                            </td>
                          )}
                          <td className="px-3 py-3">
                            {RoleLabels[member.role] ? (
                              <span
                                className="member-role rounded-md px-2 py-0.5 text-xs font-medium"
                                data-role={member.role}
                              >
                                {RoleLabels[member.role]}
                              </span>
                            ) : (
                              "—"
                            )}
                          </td>
                          <td className="px-3 py-3">
                            <span
                              className={
                                joined
                                  ? "rounded-md bg-state-success/10 px-2 py-0.5 text-xs text-state-success"
                                  : "rounded-md bg-bg-card px-2 py-0.5 text-xs"
                              }
                            >
                              {StatusLabels[member.status] ?? "—"}
                            </span>
                          </td>
                          <td className="px-3 py-3">
                            {joined && member.joined_at ? FormatDate.format(member.joined_at) : "—"}
                          </td>
                          {canManage && (
                            <td className="px-3 py-3">
                              <form
                                className="flex items-center justify-end gap-1"
                                onSubmit={handleMemberAction}
                              >
                                <input type="hidden" name="member" value={member.user_id} />
                                {hasDepartments && joined && (
                                  <button
                                    type="submit"
                                    value="assign"
                                    className="workspace-row-action"
                                    aria-label="分配部门"
                                    title="分配部门"
                                    disabled={busy}
                                  >
                                    <Network size={15} />
                                  </button>
                                )}
                                {removable && (
                                  <>
                                    <button
                                      type="button"
                                      className="workspace-row-action"
                                      aria-label="更多操作"
                                      title="更多操作"
                                      disabled={busy}
                                      onClick={(event) => {
                                        const button = event.currentTarget;
                                        const menu = button.nextElementSibling as HTMLElement;
                                        const rect = button.getBoundingClientRect();
                                        menu.showPopover();
                                        menu.style.left =
                                          Math.max(0, rect.right - menu.offsetWidth) + "px";
                                        menu.style.top =
                                          (rect.bottom + menu.offsetHeight > window.innerHeight
                                            ? rect.top - menu.offsetHeight
                                            : rect.bottom) + "px";
                                      }}
                                    >
                                      <Ellipsis size={16} />
                                    </button>
                                    <div
                                      className="member-menu text-sm"
                                      ref={(element) => {
                                        if (element) element.popover = "auto";
                                      }}
                                      onClick={(e) => e.currentTarget.hidePopover()}
                                    >
                                      {joined && (
                                        <button type="submit" value="changeRole" disabled={busy}>
                                          修改角色
                                        </button>
                                      )}
                                      {current.role === "owner" && joined && hasDepartments && (
                                        <button type="submit" value="owner" disabled={busy}>
                                          转让所有权
                                        </button>
                                      )}
                                      <button
                                        type="submit"
                                        value="remove"
                                        className="text-state-error"
                                        disabled={busy}
                                      >
                                        {joined
                                          ? "移除"
                                          : member.status === "4"
                                            ? "拒绝申请"
                                            : "撤销邀请"}
                                      </button>
                                    </div>
                                  </>
                                )}
                              </form>
                            </td>
                          )}
                        </tr>
                      );
                    })
                  )}
                </tbody>
              </table>
            </div>
            {pageCount > 1 && (
              <div className="flex items-center justify-end gap-3 text-sm">
                <span>
                  第 {page} / {pageCount} 页，共 {total} 条
                </span>
                <Button
                  variant="outline"
                  disabled={page <= 1 || loadingMembers || busy}
                  onClick={previousPage}
                >
                  上一页
                </Button>
                <Button
                  variant="outline"
                  disabled={page >= pageCount || loadingMembers || busy}
                  onClick={nextPage}
                >
                  下一页
                </Button>
              </div>
            )}
          </>
        )}

        {current && tab === "departments" && (
          <DepartmentDirectory
            key={current.id}
            company={current.name}
            total={current.member_count ?? directory?.member_count}
            items={departments}
            loading={!directory}
            busy={busy}
            manage={canManage}
            teamPath={teamPath}
            revision={revision}
            remove={removeDepartment}
            edit={(item) => {
              setFormError("");
              setForm({ kind: "renameDepartment", department: item });
            }}
            create={(parentID) => {
              setFormError("");
              setForm({ kind: "createDepartment", parentID });
            }}
            assign={(department, addOnly) => {
              setFormError("");
              setManaged({ department, addOnly });
            }}
          />
        )}

        {current && tab === "roles" && <WorkspaceRolesPanel />}

        {current && tab === "audit" && canManage && <WorkspaceAuditPanel teamPath={teamPath} />}
      </div>
    </section>
  );
}
