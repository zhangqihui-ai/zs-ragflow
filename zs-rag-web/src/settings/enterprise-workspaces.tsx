import { CreateButton } from '@/components/create-button';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { useEffect, useRef, useState, type ChangeEvent, type FormEvent, type MouseEvent } from 'react';
import { FormDialog } from '../form-dialog';
import { api, apiEnvelope, readSession } from '../session';
import { loadWorkspaces, switchWorkspaceAndNavigate, type Workspace, type WorkspaceTeams } from '../workspace-api';

const TenantEndpoint = '/api/v1/tenants';
const PageSize = 20;
const RoleLabels: Record<string, string> = { owner: '所有者', admin: '管理员', normal: '成员' };
const StatusLabels: Record<string, string> = { '1': '已加入', '2': '待接受', '4': '待审核' };
const SelectStyle = 'h-9 max-w-full truncate rounded-md border border-border-default bg-bg-base px-3 text-sm';
const TeamTabs = [
  { id: 'teams', label: '团队空间' },
  { id: 'members', label: '成员' },
  { id: 'departments', label: '部门' },
] as const;
const InputDialogs = {
  createTeam: { title: '创建团队空间', field: '团队空间名称', submit: '创建' },
  renameTeam: { title: '修改团队空间名称', field: '团队空间名称', submit: '保存名称' },
  createDepartment: { title: '新建部门', field: '部门名称', submit: '创建' },
  renameDepartment: { title: '修改部门名称', field: '部门名称', submit: '保存名称' },
  invite: { title: '邀请成员', field: '成员邮箱', submit: '发送邀请' },
  assign: { title: '分配部门', submit: '确认分配' },
} as const;


type Membership = {
  user_id: string;
  nickname: string;
  email: string;
  role: string;
  status: string;
  department_id: string | null;
};

type Department = { id: string; name: string; member_count: number };
type DepartmentData = { departments: Department[]; member_count: number };
type Invitation = { tenant_id: string; nickname: string; status: string };
type TeamTab = (typeof TeamTabs)[number]['id'];
type FormMode =
  | { kind: 'createTeam' | 'invite' | 'assign' | 'createDepartment' }
  | { kind: 'renameTeam'; team: Workspace }
  | { kind: 'renameDepartment'; department: Department };

function canManageTeam(team?: Workspace) {
  return team?.role === 'owner' || team?.role === 'admin';
}

function workspaceRequest<T>(path: string, method: string, body?: object) {
  return api<T>(path, { method, body: body && JSON.stringify(body) }, readSession());
}

export default function EnterpriseWorkspaces() {
  const [workspace, setWorkspace] = useState<WorkspaceTeams>();
  const [invitations, setInvitations] = useState<Invitation[]>([]);
  const [directory, setDirectory] = useState<DepartmentData>();
  const [members, setMembers] = useState<Membership[]>([]);
  const [total, setTotal] = useState(0);
  const [requestedTab, setTab] = useState<TeamTab>(() => {
    const tab = new URLSearchParams(window.parent.location.search).get('tab');
    return TeamTabs.find(({ id }) => id === tab)?.id ?? 'members';
  });
  const [keywords, setKeywords] = useState('');
  const [department, setDepartment] = useState('');
  const [page, setPage] = useState(1);
  const [selected, setSelected] = useState<string[]>([]);
  const [form, setForm] = useState<FormMode>();
  const [revision, setRevision] = useState(0);
  const [loading, setLoading] = useState(true);
  const [loadingMembers, setLoadingMembers] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [formError, setFormError] = useState('');
  const pending = useRef(false);

  const inputDialog = form && InputDialogs[form.kind];

  const teams = workspace?.teams.filter(({ workspace_type }) => workspace_type === 'enterprise' || workspace_type === 'personal') ?? [];
  const current = teams.find(({ id }) => id === workspace?.current_id);
  const hasDepartments = current?.workspace_type === 'enterprise';
  const tab = !current ? 'teams' : requestedTab === 'departments' && !hasDepartments ? 'members' : requestedTab;
  const currentName = form?.kind === 'renameDepartment' ? form.department.name
    : form?.kind === 'renameTeam' ? form.team.name : undefined;
  const teamID = current?.id;
  const canManage = canManageTeam(current);
  const teamPath = TenantEndpoint + '/' + encodeURIComponent(teamID ?? '');
  const departments = directory?.departments ?? [];
  const pageCount = Math.max(1, Math.ceil(total / PageSize));

  function showError(reason: unknown) {
    setError(reason instanceof Error ? reason.message : '操作失败，请重试。');
  }

  useEffect(() => {
    const request = new AbortController();
    Promise.all([
      loadWorkspaces(request.signal),
      api<Invitation[]>(TenantEndpoint, { signal: request.signal }, readSession()),
    ]).then(([selection, memberships]) => {
      setWorkspace(selection);
      setInvitations(memberships.filter(({ status }) => status === '2'));
    }).catch((reason) => {
      if (!request.signal.aborted) showError(reason);
    }).finally(() => {
      if (!request.signal.aborted) setLoading(false);
    });
    return () => request.abort();
  }, [revision]);

  useEffect(() => {
    if (!teamID || !hasDepartments) return;
    const request = new AbortController();
    api<DepartmentData>(teamPath + '/departments', { signal: request.signal }, readSession())
      .then(setDirectory)
      .catch((reason) => {
        if (!request.signal.aborted) showError(reason);
      });
    return () => request.abort();
  }, [hasDepartments, teamID, teamPath, revision]);

  useEffect(() => {
    if (!teamID || tab !== 'members') return;
    const request = new AbortController();
    const query = new URLSearchParams({ page: String(page), page_size: String(PageSize) });
    if (keywords.trim()) query.set('keywords', keywords.trim());
    if (hasDepartments && department) query.set('department_id', department);
    setLoadingMembers(true);
    apiEnvelope<Membership[]>(teamPath + '/users?' + query, { signal: request.signal }, readSession())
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
  }, [teamID, teamPath, tab, hasDepartments, department, keywords, page, revision]);

  async function submit(action: () => Promise<unknown>, reportError = showError) {
    if (pending.current) return;
    pending.current = true;
    setBusy(true);
    setError('');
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
    if (next === 'members') url.searchParams.delete('tab');
    else url.searchParams.set('tab', next);
    host.history.replaceState(host.history.state, '', url);
    setTab(next);
    setForm(undefined);
    setSelected([]);
  }

  function showDepartmentMembers(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setDepartment(String(new FormData(event.currentTarget).get('department')));
    setKeywords('');
    setPage(1);
    showTab('members');
  }

  function changePage(next: number) {
    setPage(next);
    setSelected([]);
    if (form?.kind === 'assign') setForm(undefined);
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
    setSelected((previous) => checked ? [...previous, value] : previous.filter((id) => id !== value));
  }

  function openForm(event: MouseEvent<HTMLButtonElement>) {
    const kind = event.currentTarget.value as FormMode['kind'];
    if (kind !== 'renameDepartment' && kind !== 'renameTeam') {
      setFormError('');
      setForm({ kind });
    }
  }

  function closeForm() {
    if (pending.current) return;
    setForm(undefined);
    setFormError('');
  }

  function showFormError(reason: unknown) {
    setFormError(reason instanceof Error ? reason.message : '操作失败，请重试。');
  }

  function handleForm(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!form) return;
    const data = new FormData(event.currentTarget);
    const name = String(data.get('name') ?? '').trim();
    if (data.has('name') && !name) {
      showFormError(new Error('请输入名称。'));
      return;
    }
    setFormError('');
    void submit(async () => {
      switch (form.kind) {
        case 'createTeam': {
          const created = await workspaceRequest<Workspace>(TenantEndpoint, 'POST', { name });
          try {
            await switchWorkspaceAndNavigate(created.id);
          } catch {
            showError(new Error('团队空间已创建，暂时无法切换。请从空间列表选择新团队。'));
          }
          break;
        }
        case 'renameTeam':
          await workspaceRequest(TenantEndpoint + '/' + encodeURIComponent(form.team.id) + '/workspace', 'PATCH', { name });
          window.parent.location.reload();
          break;
        case 'invite':
          await workspaceRequest(teamPath + '/users', 'POST', { email: String(data.get('email')).trim() });
          break;
        case 'createDepartment':
          await workspaceRequest(teamPath + '/departments', 'POST', { name });
          break;
        case 'renameDepartment':
          await workspaceRequest(teamPath + '/departments/' + encodeURIComponent(form.department.id), 'PATCH', { name });
          break;
        case 'assign':
          await workspaceRequest(teamPath + '/departments/assignment', 'PATCH', {
            department_id: data.get('department') === 'unassigned' ? null : String(data.get('department')),
            user_ids: selected,
          });
          break;
      }
    }, showFormError);
  }

  function handleArchive(team: Workspace) {
    if (!window.confirm(`归档「${team.name}」后，所有成员都将无法进入该团队空间。确定归档？`)) return;
    void submit(async () => {
      await workspaceRequest(TenantEndpoint + '/' + encodeURIComponent(team.id) + '/workspace', 'DELETE');
      window.parent.location.reload();
    });
  }

  function handleAccept(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const id = String(new FormData(event.currentTarget).get('tenant'));
    void submit(async () => {
      await workspaceRequest(TenantEndpoint + '/' + encodeURIComponent(id), 'PATCH');
      await switchWorkspaceAndNavigate(id);
    });
  }

  function handleMemberAction(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const id = String(data.get('member'));
    const action = (event.nativeEvent as SubmitEvent).submitter?.getAttribute('value');
    if (!action) return;
    if (action === 'assign') {
      setSelected([id]);
      setFormError('');
      setForm({ kind: 'assign' });
      return;
    }
    if (action === 'owner' && !window.confirm('确定将团队空间所有权转让给此成员？')) return;
    if (action === 'remove' && !window.confirm('确定移除此成员或撤销邀请？')) return;
    void submit(() => action === 'remove'
      ? workspaceRequest(teamPath + '/users', 'DELETE', { user_id: id })
      : workspaceRequest(teamPath + '/users/' + encodeURIComponent(id), 'PATCH', { role: action }));
  }

  function handleDepartmentAction(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const id = String(new FormData(event.currentTarget).get('department'));
    const target = departments.find((item) => item.id === id);
    if (!target) return;
    if ((event.nativeEvent as SubmitEvent).submitter?.getAttribute('value') === 'rename') {
      setFormError('');
      setForm({ kind: 'renameDepartment', department: target });
      return;
    }
    if (window.confirm('确定删除该空部门？')) {
      void submit(async () => {
        await workspaceRequest(teamPath + '/departments/' + encodeURIComponent(id), 'DELETE');
        if (department === id) setDepartment('');
      });
    }
  }


  return (
    <section className="team-management min-w-0 text-text-primary" aria-label="团队空间">
      <header className="flex flex-wrap items-center justify-between gap-3 border-b border-border-default bg-bg-base px-4 py-3">
        <div className="flex min-w-0 flex-wrap items-center gap-3">
          <h1 className="text-xl font-medium">团队空间</h1>
          {current && tab !== 'teams' && <span className="break-all text-sm text-text-secondary">{current.name}</span>}
        </div>
        {hasDepartments && directory && tab === 'members' && <span className="text-sm text-text-secondary">正式成员 {directory.member_count} 人</span>}
      </header>

      <div className="space-y-4 px-4 py-4">
        {error && <p role="alert" className="break-words rounded border border-border-default bg-bg-base p-3">{error}</p>}
        {invitations.length > 0 && (
          <details className="rounded border border-border-default bg-bg-base p-3">
            <summary className="cursor-pointer text-sm">收到的邀请 ({invitations.length})</summary>
            {invitations.map((invitation) => (
              <form key={invitation.tenant_id} className="mt-2 flex items-center justify-between gap-3" onSubmit={handleAccept}>
                <input name="tenant" type="hidden" value={invitation.tenant_id} />
                <span className="min-w-0 break-all">{invitation.nickname}</span>
                <Button type="submit" variant="outline" disabled={busy}>接受邀请</Button>
              </form>
            ))}
          </details>
        )}
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border-default">
          <nav className="flex gap-4" aria-label="团队空间视图">
          {TeamTabs.filter(({ id }) => id !== 'departments' || hasDepartments).map(({ id, label }) => (
              <button key={id} type="button" onClick={() => showTab(id)} aria-current={tab === id ? 'page' : undefined}
                disabled={busy || (id !== 'teams' && !current)}
                className={tab === id ? 'border-b-2 border-nav-active-text px-3 py-2 font-medium text-nav-active-text' : 'px-3 py-2 text-text-secondary disabled:opacity-50'}>
                {label}
              </button>
            ))}
          </nav>
          {(tab === 'teams' || canManage) && (
            <CreateButton type="button" value={tab === 'teams' ? 'createTeam' : tab === 'members' ? 'invite' : 'createDepartment'}
              disabled={busy} className="mb-2" onClick={openForm}>
              {tab === 'teams' ? '创建团队空间' : tab === 'members' ? '邀请成员' : '新建部门'}
            </CreateButton>
          )}
        </div>
        {form && inputDialog && (
          <FormDialog key={form.kind} title={inputDialog.title} submitLabel={inputDialog.submit} busy={busy}
            submitDisabled={form?.kind === 'assign' && !selected.length}
            error={formError} onSubmit={handleForm} onDismiss={closeForm} container={window.parent.document.body}>
            {'field' in inputDialog ? (
              <label>{inputDialog.field}
                {form.kind === 'invite' ? (
                  <input name="email" type="email" placeholder="输入已注册账号的邮箱" required autoFocus disabled={busy} />
                ) : (
                  <input name="name" defaultValue={currentName} placeholder={'输入' + inputDialog.field}
                    required autoFocus maxLength={128} disabled={busy} />
                )}
              </label>
            ) : (
              <label>为 {selected.length} 位成员分配部门
                <select name="department" defaultValue="" required autoFocus disabled={busy}>
                  <option value="" disabled>选择部门</option>
                  <option value="unassigned">未分配</option>
                  {departments.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
                </select>
              </label>
            )}
          </FormDialog>
        )}
        {tab === 'teams' && (
          <div className="team-table-scroll rounded-lg border border-border-default bg-bg-base">
            <table className="team-workspaces-table w-full table-fixed text-left text-sm" aria-label="团队空间列表" aria-busy={loading}>
              <thead className="border-b border-border-default bg-bg-card text-text-secondary">
                <tr>
                  <th scope="col" className="w-1/2 px-4 py-3">团队空间名称</th>
                  <th scope="col" className="w-28 px-4 py-3">我的角色</th>
                  <th scope="col" className="px-4 py-3">操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border-default">
                {teams.map((team) => (
                  <tr key={team.id}>
                    <th scope="row" className="px-4 py-3">
                      <div className="flex min-w-0 items-center gap-2">
                        <span className="truncate" title={team.name}>{team.name}</span>
                        {team.id === teamID && <span className="shrink-0 text-xs font-normal text-text-secondary">当前空间</span>}
                      </div>
                    </th>
                    <td className="px-4 py-3">
                      <span className={canManageTeam(team)
                        ? 'inline-flex rounded-md bg-state-success/10 px-2 py-0.5 text-xs font-medium text-state-success'
                        : 'inline-flex rounded-md bg-bg-card px-2 py-0.5 text-xs text-text-secondary'}>
                        {RoleLabels[team.role] ?? '成员'}
                      </span>
                    </td>
                    <td className="px-4 py-3">
                      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                        {team.id !== teamID && (
                          <button type="button" className="text-nav-active-text" disabled={busy}
                            onClick={() => void submit(() => switchWorkspaceAndNavigate(team.id))}>切换</button>
                        )}
                        {team.workspace_type === 'enterprise' && canManageTeam(team) && (
                          <button type="button" disabled={busy} onClick={() => {
                            setFormError('');
                            setForm({ kind: 'renameTeam', team });
                          }}>修改名称</button>
                        )}
                        {team.workspace_type === 'enterprise' && team.role === 'owner' && (
                          <button type="button" disabled={busy} onClick={() => handleArchive(team)}>归档</button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
                {!teams.length && (
                  <tr><td colSpan={3} className="p-6 text-center text-text-secondary">
                    {loading ? '正在加载团队空间…' : '暂无团队空间，可以创建团队空间或接受邀请。'}
                  </td></tr>
                )}
              </tbody>
            </table>
          </div>
        )}

        {current && tab === 'members' && (
          <>
            <div className="flex flex-wrap items-center gap-3">
              <Input className="max-w-xs" value={keywords} onChange={handleKeywords} placeholder="搜索姓名或邮箱" aria-label="搜索姓名或邮箱" />
              {hasDepartments && (
                <select className={SelectStyle + ' w-44'} value={department} onChange={handleDepartmentFilter} aria-label="按部门筛选">
                  <option value="">全部部门</option>
                  <option value="unassigned">未分配</option>
                  {departments.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
                </select>
              )}
              {hasDepartments && canManage && selected.length > 0 && (
                <Button type="button" variant="outline" value="assign" onClick={openForm} disabled={busy}>分配部门 ({selected.length})</Button>
              )}
            </div>
            <div className="team-table-scroll rounded-lg border border-border-default bg-bg-base">
              <table className="team-members-table w-full table-fixed text-left text-sm" aria-busy={loadingMembers}>
                <thead className="border-b border-border-default bg-bg-card text-text-secondary">
                  <tr>
                    {hasDepartments && canManage && <th className="w-10 px-3 py-3" scope="col"><span className="sr-only">选择成员</span></th>}
                    <th className="team-column-member px-3 py-3" scope="col">成员</th>
                    <th className="team-column-email px-3 py-3" scope="col">邮箱</th>
                    {hasDepartments && <th className="team-column-department px-3 py-3" scope="col">部门</th>}
                    <th className="team-column-role px-3 py-3" scope="col">角色</th>
                    <th className="team-column-status px-3 py-3" scope="col">状态</th>
                    {canManage && <th className="px-3 py-3" scope="col">操作</th>}
                  </tr>
                </thead>
                <tbody className="divide-y divide-border-default">
                  {loadingMembers || !members.length ? (
                    <tr><td colSpan={4 + Number(hasDepartments) + Number(canManage) + Number(hasDepartments && canManage)}
                      className="p-6 text-center text-text-secondary">
                      {loadingMembers ? '正在加载成员…' : '暂无符合条件的成员'}
                    </td></tr>
                  ) : members.map((member) => {
                    const joined = member.status === '1';
                    const memberDepartment = departments.find(({ id }) => id === member.department_id);
                    const removable = member.role !== 'owner' && (member.role !== 'admin' || current.role === 'owner');
                    return (
                      <tr key={member.user_id}>
                        {hasDepartments && canManage && <td className="px-3 py-3">{joined && (
                          <input type="checkbox" value={member.user_id} checked={selected.includes(member.user_id)}
                            onChange={handleSelection} aria-label={'选择 ' + (member.nickname || member.email)} disabled={busy} />
                        )}</td>}
                        <th scope="row" className="truncate px-3 py-3" title={member.nickname || member.email}>{member.nickname || member.email}</th>
                        <td className="truncate px-3 py-3" title={member.email}>{member.email}</td>
                        {hasDepartments && <td className="truncate px-3 py-3" title={memberDepartment?.name}>{joined ? memberDepartment?.name || '未分配' : '—'}</td>}
                        <td className="px-3 py-3">{RoleLabels[member.role] ?? '—'}</td>
                        <td className="px-3 py-3">{StatusLabels[member.status] ?? '—'}</td>
                        {canManage && (
                          <td className="px-3 py-3">
                            <form className="flex flex-wrap items-center gap-2" onSubmit={handleMemberAction}>
                              <input type="hidden" name="member" value={member.user_id} />
                              {hasDepartments && joined && <button type="submit" value="assign" className="text-nav-active-text" disabled={busy}>分配部门</button>}
                              {current.role === 'owner' && joined && member.role !== 'owner' && (
                                <>
                                  <button type="submit" value={member.role === 'admin' ? 'normal' : 'admin'} disabled={busy}>
                                    {member.role === 'admin' ? '设为成员' : '设为管理员'}
                                  </button>
                                  {hasDepartments && <button type="submit" value="owner" disabled={busy}>转让所有权</button>}
                                </>
                              )}
                              {removable && <button type="submit" value="remove" disabled={busy}>{joined ? '移除' : '撤销邀请'}</button>}
                            </form>
                          </td>
                        )}
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
            {pageCount > 1 && (
              <div className="flex items-center justify-end gap-3 text-sm">
                <span>第 {page} / {pageCount} 页，共 {total} 条</span>
                <Button variant="outline" disabled={page <= 1 || loadingMembers || busy}
                  onClick={previousPage}>上一页</Button>
                <Button variant="outline" disabled={page >= pageCount || loadingMembers || busy}
                  onClick={nextPage}>下一页</Button>
              </div>
            )}
          </>
        )}

        {current && tab === 'departments' && (
          <div className="team-table-scroll rounded-lg border border-border-default bg-bg-base">
            <table className="team-departments-table w-full table-fixed text-left text-sm">
              <thead className="border-b border-border-default bg-bg-card text-text-secondary">
                <tr><th className="w-1/2 px-4 py-3">部门名称</th><th className="px-4 py-3">成员数</th>{canManage && <th className="px-4 py-3">操作</th>}</tr>
              </thead>
              <tbody className="divide-y divide-border-default">
                {departments.length ? departments.map((item) => (
                  <tr key={item.id}>
                    <th scope="row" className="truncate px-4 py-3" title={item.name}>{item.name}</th>
                    <td className="px-4 py-3">
                      <form onSubmit={showDepartmentMembers}>
                        <input type="hidden" name="department" value={item.id} />
                        <button type="submit" className="text-nav-active-text" aria-label={'查看 ' + item.name + ' 成员'}>{item.member_count} 人</button>
                      </form>
                    </td>
                    {canManage && (
                      <td className="px-4 py-3">
                        <form className="flex flex-wrap items-center gap-3" onSubmit={handleDepartmentAction}>
                          <input type="hidden" name="department" value={item.id} />
                          <button type="submit" value="rename" className="text-nav-active-text" disabled={busy}>改名</button>
                          <button type="submit" value="delete" disabled={busy || item.member_count > 0}
                            title={item.member_count > 0 ? '请先转移该部门的成员' : undefined}>删除</button>
                        </form>
                      </td>
                    )}
                  </tr>
                )) : (
                  <tr><td colSpan={canManage ? 3 : 2} className="p-6 text-center text-text-secondary">
                    {!directory ? '正在加载部门…' : canManage ? '暂无部门，点击「新建部门」创建第一个部门。' : '暂无部门'}
                  </td></tr>
                )}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </section>
  );
}
