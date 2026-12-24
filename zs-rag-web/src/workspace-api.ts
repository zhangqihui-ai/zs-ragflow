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
  teams: Workspace[];
};

export function switchWorkspace(id: string) {
  return api(
    teamsEndpoint + "/" + encodeURIComponent(id) + "/switch",
    { method: "POST" },
    readSession(),
  );
}

export async function loadWorkspaces(signal?: AbortSignal) {
  const selection = await api<WorkspaceTeams>(teamsEndpoint, { signal }, readSession());
  if (!signal?.aborted) {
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
  if (!path || path === "/user-setting/team") {
    host.location.reload();
  } else {
    host.location.assign("/datasets");
  }
}
