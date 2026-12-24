import { api, readSession } from "./session";

export const teamsEndpoint = "/api/v1/users/me/workspace-teams";

export type Workspace = {
  id: string;
  name: string;
  workspace_type: string;
  role: string;
  role_id?: string;
  role_name?: string;
  department_name?: string;
  parent_department_name?: string;
  description?: string;
  create_time?: number;
  storage_quota_bytes?: number;
  storage_used_bytes?: number;
  member_count?: number;
  pending_count?: number;
  requested_count?: number;
  dataset_count?: number;
};

export type WorkspaceTeams = {
  current_id: string;
  platform_admin?: boolean;
  management_until?: number;
  must_change_password?: boolean;
  teams: Workspace[];
};

type WorkspaceBridgeWindow = Window & {
  __zsWorkspace?: { data: WorkspaceTeams; updatedAt: number };
};

export function publishSharedWorkspace(data: WorkspaceTeams | undefined) {
  const host = window as WorkspaceBridgeWindow;
  if (data) host.__zsWorkspace = { data, updatedAt: Date.now() };
  else delete host.__zsWorkspace;
}

export function readSharedWorkspace(): { data: WorkspaceTeams; updatedAt: number } | undefined {
  try {
    return (window.parent as WorkspaceBridgeWindow).__zsWorkspace;
  } catch {
    return undefined;
  }
}

export function switchWorkspace(id: string) {
  return api(
    teamsEndpoint + "/" + encodeURIComponent(id) + "/switch",
    { method: "POST" },
    readSession(),
  );
}

export async function loadWorkspaces(signal?: AbortSignal) {
  const selection = await api<WorkspaceTeams>(teamsEndpoint, { signal }, readSession());
  if (
    !signal?.aborted &&
    !selection.must_change_password &&
    !selection.current_id &&
    selection.teams.length &&
    !selection.platform_admin
  ) {
    const last = localStorage.getItem("zs.lastEnterprise");
    const next = selection.teams.find((t) => t.id === last) ?? selection.teams[0];
    await switchWorkspace(next.id);
    selection.current_id = next.id;
  }
  if (!signal?.aborted) {
    if (selection.current_id && !selection.management_until)
      localStorage.setItem("zs.lastEnterprise", selection.current_id);
    const active = selection.teams.find(({ id }) => id === selection.current_id);
    sessionStorage.setItem("ragflow.activeWorkspace", selection.current_id);
    sessionStorage.setItem("ragflow.activeWorkspaceType", active?.workspace_type ?? "");
  }
  return selection;
}

export async function switchWorkspaceAndNavigate(id: string) {
  await switchWorkspace(id);
  sessionStorage.setItem("ragflow.activeWorkspace", id);
  const host = window.parent;
  const path = host.location.pathname.replace(/\/+$/, "");
  if (path === "/user-setting/team") {
    host.location.assign(path);
  } else if (!path) {
    host.location.reload();
  } else {
    host.location.assign("/datasets");
  }
}
