import { CardContainer } from '@/components/card-container';
import { useFetchUserInfo } from '@/hooks/use-user-setting-request';
import { useQuery } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { api, readSession } from '../session';
import { teamsEndpoint, type WorkspaceTeams } from '../workspace-api';

export function PersonalChatHeading() {
  const { data: user } = useFetchUserInfo();
  const name = user.nickname || user.email;
  const title = name ? `${name} 创建的聊天` : '我创建的聊天';
  return (
    <span className="compilation-filter workspace-owner-filter">
      <span id="personal-chats" className="compilation-owner-label" title={title}>{title}</span>
    </span>
  );
}

export function ChatGroups<T extends { user_id?: string; tenant_id: string; permission?: string }>({ chats, renderChat }: {
  chats: T[];
  renderChat: (chat: T) => ReactNode;
}) {
  const { data: user } = useFetchUserInfo();
  const { data: workspace } = useQuery({
    queryKey: [teamsEndpoint],
    queryFn: ({ signal }) => api<WorkspaceTeams>(teamsEndpoint, { signal }, readSession()),
  });
  const workspaceName = workspace?.teams.find(({ id }) => id === workspace.current_id)?.name;
  const personal: T[] = [];
  const shared: T[] = [];
  for (const chat of chats) {
    if (chat.permission !== 'team' && user.id && (chat.user_id || chat.tenant_id) === user.id) personal.push(chat);
    else shared.push(chat);
  }

  const workspaceTitle = workspaceName ? `${workspaceName}聊天` : '空间聊天';
  return (
    <div className="chat-groups min-h-0 flex-1 overflow-auto px-5">
      <section aria-labelledby="personal-chats">
        {personal.length ? <CardContainer>{personal.map(renderChat)}</CardContainer> : <p>本页暂无聊天</p>}
      </section>
      <section aria-labelledby="workspace-chats">
        <h2 id="workspace-chats" title={workspaceTitle}>{workspaceTitle}</h2>
        {shared.length ? <CardContainer>{shared.map(renderChat)}</CardContainer> : <p>本页暂无聊天</p>}
      </section>
    </div>
  );
}
