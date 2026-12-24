import { useEffect, useState, type FormEvent } from "react";
import {
  Building2,
  Users,
  History,
  LogIn,
  HardDrive,
  Archive,
  RotateCcw,
  UserPlus,
  KeyRound,
  Pencil,
  Power,
} from "lucide-react";
import { api, readSession, clearSession, encryptPassword } from "./session";
import { switchWorkspace, switchWorkspaceAndNavigate, type WorkspaceTeams } from "./workspace-api";
import { FormDialog } from "./form-dialog";
import "./platform.css";

const Base = "/api/v1/platform/";
const Tabs = [
  { key: "teams", name: "企业管理", Icon: Building2 },
  { key: "users", name: "用户管理", Icon: Users },
  { key: "audit", name: "平台审计", Icon: History },
];
const Labels = {
  enter: "进入企业",
  exit: "退出管理访问",
  quota: "调整存储配额",
  archive: "归档企业",
  restore: "恢复企业",
  assign: "分配企业",
  disable: "禁用账号",
  enable: "启用账号",
  rename: "编辑用户",
  reset: "重置密码",
  "create-user": "创建用户",
  "create-enterprise": "创建企业",
};
type Action = keyof typeof Labels;
type User = {
  id: string;
  email: string;
  nickname: string;
  is_active: string;
  is_superuser: boolean;
  create_time: number;
};
type Team = {
  id: string;
  name: string;
  status: string;
  storage_quota_bytes: number;
  description: string;
};
type Overview = {
  users: User[];
  teams: Team[];
  members: { user_id: string; tenant_id: string; role: string }[];
  departments: { id: string; tenant_id: string; name: string }[];
  usage: { TenantID: string; DatasetCount: number; UsedBytes: number }[];
  events: {
    id: string;
    actor: string;
    tenant_id: string;
    action: string;
    target: string;
    reason: string;
    at: number;
  }[];
};
type Dialog = { action: Action; user?: User; team?: Team };
function message(e: unknown) {
  return e instanceof Error ? e.message : "操作失败，请重试";
}
function post(action: string, data: object = {}) {
  return api(Base + action, { method: "POST", body: JSON.stringify(data) }, readSession());
}
function reload() {
  location.reload();
}
function logout() {
  location.assign("/logout");
}

export function EnterpriseGate({
  workspace,
  error,
}: {
  workspace?: WorkspaceTeams;
  error: string;
}) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const password = workspace?.must_change_password;
  function close() {
    setOpen(false);
  }
  function create() {
    setOpen(true);
  }
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const fields = new FormData(e.currentTarget);
    setBusy(true);
    setProblem("");
    try {
      if (password) {
        const token = readSession();
        await post("password", { password: encryptPassword(String(fields.get("password"))) });
        if (token) clearSession(token);
        location.replace("/login");
        return;
      }
      const team = await api<{ id: string }>(
        "/api/v1/tenants",
        {
          method: "POST",
          body: JSON.stringify({
            name: fields.get("name"),
            description: fields.get("description"),
          }),
        },
        readSession(),
      );
      await switchWorkspace(team.id);
      location.replace("/");
    } catch (e) {
      setProblem(message(e));
      setBusy(false);
    }
  }
  return (
    <main className="enterprise-gate">
      <section className="panel">
        <Building2 size={26} />
        <h2>{password ? "修改初始密码" : "欢迎使用 ZS-RAG"}</h2>
        <p>
          {error ||
            (password
              ? "请先设置新密码，然后重新登录。"
              : workspace
                ? "你还没有加入企业。创建企业空间，或联系企业管理员添加你的账号。"
                : "正在加载企业列表…")}
        </p>
        <div className="enterprise-actions">
          {workspace && !password && (
            <button className="button auth-primary" onClick={create}>
              ＋ 创建企业空间
            </button>
          )}
          <button className="button" onClick={reload}>
            刷新企业列表
          </button>
          <a className="button" href="/logout">
            退出登录
          </a>
        </div>
        {(open || password) && (
          <FormDialog
            title={password ? "修改初始密码" : "创建企业空间"}
            submitLabel={password ? "保存并重新登录" : "创建并进入"}
            busy={busy}
            error={problem}
            onDismiss={password ? logout : close}
            onSubmit={submit}
          >
            {password ? (
              <label>
                新密码
                <input
                  name="password"
                  type="password"
                  autoComplete="new-password"
                  minLength={8}
                  required
                />
              </label>
            ) : (
              <>
                <label>
                  企业名称
                  <input autoFocus name="name" maxLength={100} required />
                </label>
                <label>
                  企业描述
                  <textarea name="description" maxLength={512} />
                </label>
              </>
            )}
          </FormDialog>
        )}
      </section>
    </main>
  );
}

export function PlatformNav({ tab }: { tab: string }) {
  return (
    <div className="nav-group">
      <h2>平台管理</h2>
      {Tabs.map(({ key, name, Icon }) => (
        <a
          key={key}
          className={"nav-link" + (key === tab ? " active" : "")}
          aria-current={key === tab ? "page" : undefined}
          href={"/?platform=" + key}
          target="_self"
        >
          <Icon size={16} />
          {name}
        </a>
      ))}
    </div>
  );
}

export function ManagementBanner({ until, name }: { until: number; name?: string }) {
  const [error, setError] = useState("");
  useEffect(() => {
    const timer = setTimeout(
      () => location.replace("/?platform=teams"),
      Math.max(0, until - Date.now()),
    );
    return () => clearTimeout(timer);
  }, [until]);
  async function exit() {
    try {
      await post("exit");
      location.replace("/?platform=teams");
    } catch (e) {
      setError(message(e));
    }
  }
  return (
    <div className="enterprise-actions management-banner">
      <strong>管理访问</strong>
      <span className="truncate">{name}</span>
      <span>至 {new Date(until).toLocaleTimeString()} · 操作将被记录</span>
      <button className="button" onClick={exit}>
        退出管理访问
      </button>
      {error}
    </div>
  );
}

export function PlatformPage({
  tab,
  onTabChange,
}: {
  tab: string;
  onTabChange?: (nextTab: string) => void;
}) {
  const [data, setData] = useState<Overview>();
  const [query, setQuery] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [dialog, setDialog] = useState<Dialog>();
  const [tenant, setTenant] = useState("");
  useEffect(() => {
    const request = new AbortController();
    api<Overview>(Base + "overview", { signal: request.signal }, readSession())
      .then(setData)
      .catch((e) => {
        if (!request.signal.aborted) setError(message(e));
      });
    return () => request.abort();
  }, []);
  function open(d: Dialog) {
    setDialog(d);
    setError("");
    setTenant(d.team?.id ?? "");
  }
  function close() {
    setDialog(undefined);
    setError("");
  }
  function create() {
    open({ action: tab === "users" ? "create-user" : "create-enterprise" });
  }
  const action = dialog?.action;
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!dialog || busy) return;
    const f = new FormData(e.currentTarget);
    setBusy(true);
    setError("");
    try {
      await post(dialog.action, {
        id: dialog.user?.id,
        email: dialog.user?.email ?? f.get("email"),
        name: f.get("name"),
        owner: f.get("owner"),
        tenant,
        role: f.get("role"),
        departments: f.getAll("departments"),
        quota: Math.round(Number(f.get("quota")) * 1e9),
        reason: f.get("reason"),
        password: f.has("password") ? encryptPassword(String(f.get("password"))) : undefined,
      });
      if (dialog.action === "enter") {
        sessionStorage.setItem("ragflow.activeWorkspace", tenant);
        location.assign("/user-setting/team?tab=members");
      } else reload();
    } catch (e) {
      setError(message(e));
      setBusy(false);
    }
  }
  function button(d: Dialog, Icon: typeof Users) {
    const title = Labels[d.action];
    return (
      <button
        key={d.action}
        title={title}
        aria-label={title}
        className="icon-button"
        onClick={() => open(d)}
      >
        <Icon size={15} />
      </button>
    );
  }
  const match = (value: string) => value.toLowerCase().includes(query.trim().toLowerCase());
  const columns =
    tab === "users"
      ? ["用户", "邮箱", "所属企业", "账号状态", "创建时间", "操作"]
      : tab === "audit"
        ? ["时间", "操作人", "企业", "操作", "对象", "原因"]
        : ["企业名称", "所有者", "成员", "知识库", "已用 / 配额", "状态", "操作"];
  const userName = (id?: string) => data?.users.find((u) => u.id === id)?.nickname || id || "—";
  const teamName = (id: string) => data?.teams.find((t) => t.id === id)?.name || "—";
  return (
    <main className="dashboard enterprise-admin">
      <div className="platform-tabs" role="tablist" aria-label="平台管理视图">
        {Tabs.map(({ key, name, Icon }) => {
          const active = key === tab;
          return (
            <button
              key={key}
              type="button"
              role="tab"
              aria-selected={active}
              className={"platform-tab" + (active ? " active" : "")}
              onClick={() => {
                if (onTabChange) onTabChange(key);
                else location.assign("/?platform=" + key);
              }}
            >
              <Icon size={15} />
              <span>{name}</span>
            </button>
          );
        })}
      </div>
      <div className="enterprise-actions">
        <h2>{Tabs.find((t) => t.key === tab)?.name}</h2>
        <input
          type="search"
          className="form-field"
          placeholder="搜索"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
        {tab !== "audit" && (
          <button onClick={create} className="button auth-primary">
            ＋ {tab === "users" ? "创建用户" : "创建企业"}
          </button>
        )}
      </div>
      {!dialog && error && <p role="alert">{error}</p>}
      {data && (
        <div className="panel enterprise-grid">
          <table>
            <thead>
              <tr>
                {columns.map((c) => (
                  <th key={c}>{c}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {tab === "users"
                ? data.users
                    .filter((u) => match(u.email + u.nickname))
                    .map((user) => (
                      <tr key={user.id}>
                        <td>
                          {user.nickname}
                          {user.is_superuser ? " · 平台管理员" : ""}
                        </td>
                        <td>{user.email}</td>
                        <td>
                          {data.members
                            .filter((m) => m.user_id === user.id)
                            .map((m) => teamName(m.tenant_id))
                            .join("、") || "—"}
                        </td>
                        <td>{user.is_active === "1" ? "正常" : "已禁用"}</td>
                        <td>{new Date(user.create_time).toLocaleDateString()}</td>
                        <td>
                          {!user.is_superuser && (
                            <>
                              {button({ action: "assign", user }, UserPlus)}
                              {button({ action: "rename", user }, Pencil)}
                              {button({ action: "reset", user }, KeyRound)}
                              {button(
                                { action: user.is_active === "1" ? "disable" : "enable", user },
                                Power,
                              )}
                            </>
                          )}
                        </td>
                      </tr>
                    ))
                : tab === "audit"
                  ? data.events
                      .filter((e) =>
                        match(e.action + e.reason + userName(e.actor) + teamName(e.tenant_id)),
                      )
                      .map((e) => (
                        <tr key={e.id}>
                          <td>{new Date(e.at).toLocaleString()}</td>
                          <td>{userName(e.actor)}</td>
                          <td>{teamName(e.tenant_id)}</td>
                          <td>{Labels[e.action as Action] || e.action}</td>
                          <td>{userName(e.target)}</td>
                          <td>{e.reason || "—"}</td>
                        </tr>
                      ))
                  : data.teams
                      .filter((t) => match(t.name))
                      .map((team) => {
                        const members = data.members.filter((m) => m.tenant_id === team.id);
                        const usage = data.usage?.find((row) => row.TenantID === team.id);
                        return (
                          <tr key={team.id}>
                            <td>
                              {team.name}
                              <small>{team.description}</small>
                            </td>
                            <td>{userName(members.find((m) => m.role === "owner")?.user_id)}</td>
                            <td>{members.length}</td>
                            <td>{usage?.DatasetCount ?? 0}</td>
                            <td>
                              {((usage?.UsedBytes ?? 0) / 1e9).toFixed(2)} /{" "}
                              {team.storage_quota_bytes / 1e9} GB
                            </td>
                            <td>{team.status === "1" ? "正常" : "已归档"}</td>
                            <td>
                              {team.status === "1" ? (
                                <>
                                  <button
                                    key="enter"
                                    title={Labels.enter}
                                    aria-label={Labels.enter}
                                    className="icon-button"
                                    disabled={busy}
                                    onClick={() => {
                                      setBusy(true);
                                      setError("");
                                      void switchWorkspaceAndNavigate(team.id).catch((e) => {
                                        setError(message(e));
                                        setBusy(false);
                                      });
                                    }}
                                  >
                                    <LogIn size={15} />
                                  </button>
                                  {button({ action: "quota", team }, HardDrive)}
                                  {button({ action: "archive", team }, Archive)}
                                </>
                              ) : (
                                button({ action: "restore", team }, RotateCcw)
                              )}
                            </td>
                          </tr>
                        );
                      })}
            </tbody>
          </table>
        </div>
      )}
      {dialog && action && (
        <FormDialog
          title={Labels[action]}
          busy={busy}
          error={error}
          onSubmit={submit}
          onDismiss={close}
          submitLabel="确定"
          danger={action === "disable" || action === "archive"}
        >
          <p className="break-words">{dialog.user?.email || dialog.team?.name}</p>
          {action === "enter" && (
            <label>
              管理访问原因（30 分钟内可访问私有资源，操作将被记录）
              <textarea required name="reason" maxLength={512} />
            </label>
          )}
          {action === "quota" && (
            <label>
              配额（GB）
              <input
                name="quota"
                type="number"
                min="0.01"
                step="0.01"
                required
                defaultValue={(dialog.team?.storage_quota_bytes ?? 1e10) / 1e9}
              />
            </label>
          )}
          {action === "create-enterprise" && (
            <>
              <label>
                企业名称
                <input name="name" required maxLength={100} />
              </label>
              <label>
                描述
                <textarea name="reason" maxLength={512} />
              </label>
              <label>
                企业所有者
                <select name="owner" required defaultValue="">
                  <option value="" disabled>
                    选择用户
                  </option>
                  {data?.users
                    .filter((u) => u.is_active === "1" && !u.is_superuser)
                    .map((u) => (
                      <option key={u.id} value={u.id}>
                        {u.nickname} · {u.email}
                      </option>
                    ))}
                </select>
              </label>
            </>
          )}
          {(action === "create-user" || action === "rename") && (
            <label>
              用户名
              <input name="name" required defaultValue={dialog.user?.nickname} maxLength={100} />
            </label>
          )}
          {action === "create-user" && (
            <label>
              邮箱
              <input type="email" required name="email" />
            </label>
          )}
          {(action === "create-user" || action === "reset") && (
            <label>
              初始密码
              <input
                type="password"
                name="password"
                minLength={8}
                required
                autoComplete="new-password"
              />
            </label>
          )}
          {(action === "create-user" || action === "assign") && (
            <>
              <label>
                所属企业
                <select
                  value={tenant}
                  onChange={(e) => setTenant(e.target.value)}
                  required={action === "assign"}
                >
                  <option value="">暂不分配</option>
                  {data?.teams
                    .filter((t) => t.status === "1")
                    .map((t) => (
                      <option key={t.id} value={t.id}>
                        {t.name}
                      </option>
                    ))}
                </select>
              </label>
              {tenant && (
                <>
                  <label>
                    企业角色
                    <select name="role" defaultValue="normal">
                      <option value="normal">Editor</option>
                      <option value="admin">Admin</option>
                      <option value="viewer">Viewer</option>
                    </select>
                  </label>
                  <label>
                    所属部门（可多选）
                    <select key={tenant} multiple name="departments">
                      {data?.departments
                        .filter((d) => d.tenant_id === tenant)
                        .map((d) => (
                          <option key={d.id} value={d.id}>
                            {d.name}
                          </option>
                        ))}
                    </select>
                  </label>
                </>
              )}
            </>
          )}
        </FormDialog>
      )}
    </main>
  );
}
