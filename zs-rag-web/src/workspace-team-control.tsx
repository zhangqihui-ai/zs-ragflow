import { useState } from 'react';
import { switchWorkspaceAndNavigate, type WorkspaceTeams } from './workspace-api';

export function WorkspaceTeamControl({ workspace, loadError }: { workspace?: WorkspaceTeams; loadError: string }) {
  const [switching, setSwitching] = useState(false);
  const [switchError, setSwitchError] = useState('');

  async function switchTeam(id: string) {
    setSwitching(true);
    setSwitchError('');
    try {
      await switchWorkspaceAndNavigate(id);
    } catch {
      setSwitchError('空间切换失败，请重试。');
      setSwitching(false);
    }
  }

  const teams = workspace?.teams ?? [];
  const currentTeam = teams.find(({ id }) => id === workspace?.current_id);
  return (
    <div className="workspace-team-control">
      <select aria-label="切换空间" aria-busy={switching} title={currentTeam?.name || switchError || loadError || '切换空间'}
        value={currentTeam?.id ?? ''} disabled={!teams.length || switching}
        onChange={(event) => void switchTeam(event.target.value)}>
        {!currentTeam && <option value="" disabled>{switchError || loadError || (workspace ? '选择空间' : '空间')}</option>}
        {[{ personal: true, label: '个人空间' }, { personal: false, label: '团队空间' }].map(({ personal, label }) => {
          const group = teams.filter((team) => (team.workspace_type === 'personal') === personal);
          return group.length > 0 && (
            <optgroup key={label} label={label}>
              {group.map(({ id, name }) => <option key={id} value={id}>{name || id}</option>)}
            </optgroup>
          );
        })}
      </select>
      {workspace && switchError && <span className="workspace-team-error" role="alert">{switchError}</span>}
    </div>
  );
}
