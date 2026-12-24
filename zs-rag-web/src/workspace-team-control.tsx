import { useState, type FormEvent } from "react";
import { Check, ChevronDown, Plus } from "lucide-react";
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
} from "@/components/ui/dropdown-menu";
import { FormDialog } from "./form-dialog";
import { api, readSession } from "./session";
import { switchWorkspaceAndNavigate, type WorkspaceTeams } from "./workspace-api";

export function WorkspaceTeamControl({
  workspace,
  loadError,
}: {
  workspace?: WorkspaceTeams;
  loadError: string;
}) {
  const [switching, setSwitching] = useState(false);
  const [switchError, setSwitchError] = useState("");
  const [creating, setCreating] = useState(false);
  const [formError, setFormError] = useState("");
  const teams = workspace?.teams ?? [];
  const currentTeam = teams.find(({ id }) => id === workspace?.current_id);

  async function switchTeam(id: string, created = false) {
    setSwitching(true);
    setSwitchError("");
    try {
      await switchWorkspaceAndNavigate(id);
    } catch {
      setSwitchError(created ? "企业已创建，请刷新后选择新企业。" : "空间切换失败，请重试。");
      setSwitching(false);
    }
  }
  function openCreate() {
    setFormError("");
    setSwitchError("");
    setCreating(true);
  }
  async function createTeam(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    const name = String(fields.get("name") ?? "").trim();
    if (!name) {
      setFormError("请输入企业空间名称。");
      return;
    }
    setSwitching(true);
    setFormError("");
    try {
      const created = await api<{ id: string }>(
        "/api/v1/tenants",
        {
          method: "POST",
          body: JSON.stringify({
            name,
            description: String(fields.get("description") ?? "").trim(),
          }),
        },
        readSession(),
      );
      setCreating(false);
      await switchTeam(created.id, true);
    } catch (error) {
      setFormError(error instanceof Error ? error.message : "创建失败，请重试。");
      setSwitching(false);
    }
  }
  return (
    <div className="workspace-team-control">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            className="button workspace-picker"
            aria-label="切换空间"
            aria-busy={switching}
            title={currentTeam?.name || loadError || "切换空间"}
            disabled={!workspace || switching}
          >
            <span>{currentTeam?.name || loadError || "选择企业空间"}</span>
            <ChevronDown size={15} />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="workspace-options">
          <div>切换企业空间</div>
          {teams.map(({ id, name }) => (
            <DropdownMenuItem
              key={id}
              title={name || id}
              aria-current={id === currentTeam?.id}
              onSelect={() => {
                if (id !== currentTeam?.id) void switchTeam(id);
              }}
            >
              <span>{name || id}</span>
              {id === currentTeam?.id && <Check size={15} />}
            </DropdownMenuItem>
          ))}
          <DropdownMenuItem className="workspace-create" onSelect={openCreate}>
            <Plus size={15} />
            创建企业空间
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {creating && (
        <FormDialog
          title="创建企业空间"
          submitLabel="创建并进入"
          busy={switching}
          error={formError}
          onSubmit={createTeam}
          onDismiss={() => setCreating(false)}
        >
          <label>
            企业空间名称
            <input
              autoFocus
              name="name"
              placeholder="输入企业空间名称"
              maxLength={128}
              required
              disabled={switching}
            />
          </label>
          <label>
            空间描述
            <textarea name="description" rows={3} maxLength={512} disabled={switching} />
          </label>
        </FormDialog>
      )}
      {workspace && switchError && (
        <span className="workspace-team-error" role="alert">
          {switchError}
        </span>
      )}
    </div>
  );
}
